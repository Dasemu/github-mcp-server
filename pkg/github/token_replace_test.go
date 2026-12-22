package github

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/github/github-mcp-server/v2/internal/toolsnaps"
	"github.com/github/github-mcp-server/v2/pkg/managedtoken"
	"github.com/github/github-mcp-server/v2/pkg/translations"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_TokenReplace(t *testing.T) {
	tool := TokenReplace(translations.NullTranslationHelper)
	require.NoError(t, toolsnaps.Test(tool.Tool.Name, tool.Tool))

	file := filepath.Join(t.TempDir(), "token")
	t.Setenv(managedtoken.FileEnv, file)
	t.Setenv(managedtoken.BaseEnv, "github_pat_base")

	login, status := "owner", http.StatusOK
	client := mustNewGHClient(t, MockHTTPClientWithHandlers(map[string]http.HandlerFunc{
		"GET /user": func(w http.ResponseWriter, r *http.Request) {
			mockResponse(t, status, map[string]any{"login": login})(w, r)
		},
	}))
	deps := BaseDeps{Client: client}
	gateway := managedtoken.WithGateway(context.Background())
	call := func(ctx context.Context, token string) (bool, string) {
		request := createMCPRequest(map[string]any{"token": token})
		result, err := tool.Handler(deps)(ContextWithDeps(ctx, deps), &request)
		require.NoError(t, err)
		if result.IsError {
			return true, getErrorResult(t, result).Text
		}
		return false, getTextResult(t, result).Text
	}
	stored := func() string {
		token, _, err := managedtoken.FromEnv().Load()
		require.NoError(t, err)
		return token
	}

	isError, _ := call(context.Background(), "github_pat_new")
	assert.True(t, isError, "requests that did not come through the gateway are refused")
	assert.Empty(t, stored())

	isError, text := call(gateway, "github_pat_new")
	require.False(t, isError, text)
	assert.NotContains(t, text, "github_pat_new")
	assert.Equal(t, "github_pat_new", stored())

	status = http.StatusUnauthorized
	isError, _ = call(gateway, "github_pat_bad")
	assert.True(t, isError)
	assert.Equal(t, "github_pat_new", stored())

	status, login = http.StatusOK, "someone-else"
	t.Setenv(managedtoken.OwnerEnv, "owner")
	isError, _ = call(gateway, "github_pat_other")
	assert.True(t, isError)
	assert.Equal(t, "github_pat_new", stored())
}
