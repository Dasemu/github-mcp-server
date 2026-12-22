package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	ghcontext "github.com/github/github-mcp-server/v2/pkg/context"
	"github.com/github/github-mcp-server/v2/pkg/managedtoken"
	"github.com/github/github-mcp-server/v2/pkg/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWithManagedToken(t *testing.T) {
	file := filepath.Join(t.TempDir(), "token")
	t.Setenv(managedtoken.FileEnv, file)
	t.Setenv(managedtoken.BaseEnv, "github_pat_base")

	var got string
	var gateway bool
	handler := WithManagedToken(slog.New(slog.DiscardHandler))(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		info, ok := ghcontext.GetTokenInfo(r.Context())
		require.True(t, ok)
		got, gateway = info.Token, managedtoken.FromGateway(r.Context())
	}))
	serve := func(token string) {
		r := httptest.NewRequest(http.MethodPost, "/mcp", nil)
		r = r.WithContext(ghcontext.WithTokenInfo(r.Context(), &ghcontext.TokenInfo{Token: token}))
		handler.ServeHTTP(httptest.NewRecorder(), r)
	}

	serve("github_pat_base")
	assert.Equal(t, "github_pat_base", got)
	assert.True(t, gateway)

	require.NoError(t, managedtoken.FromEnv().Save("github_pat_new"))
	raw, err := os.ReadFile(file)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "github_pat_new")

	serve("github_pat_base")
	assert.Equal(t, "github_pat_new", got)

	serve("github_pat_someone")
	assert.Equal(t, "github_pat_someone", got)
	assert.False(t, gateway)

	// A new gateway token discards the stored replacement.
	t.Setenv(managedtoken.BaseEnv, "github_pat_changed")
	serve("github_pat_changed")
	assert.Equal(t, "github_pat_changed", got)
}

type scopesByToken map[string][]string

func (s scopesByToken) FetchTokenScopes(_ context.Context, token string) ([]string, error) {
	return s[token], nil
}

// Scope filtering of the tool list must follow the replacement token.
func TestManagedTokenScopesFollowTheStoredToken(t *testing.T) {
	t.Setenv(managedtoken.FileEnv, filepath.Join(t.TempDir(), "token"))
	t.Setenv(managedtoken.BaseEnv, "ghp_base")
	fetcher := scopesByToken{"ghp_base": {"public_repo"}, "ghp_new": {"repo", "admin:org"}}

	var got []string
	logger := slog.New(slog.DiscardHandler)
	handler := WithManagedToken(logger)(WithPATScopes(logger, fetcher)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got, _ = ghcontext.GetTokenScopes(r.Context())
	})))
	serve := func() {
		r := httptest.NewRequest(http.MethodPost, "/mcp", nil)
		r = r.WithContext(ghcontext.WithTokenInfo(r.Context(),
			&ghcontext.TokenInfo{Token: "ghp_base", TokenType: utils.TokenTypePersonalAccessToken}))
		handler.ServeHTTP(httptest.NewRecorder(), r)
	}

	serve()
	assert.Equal(t, []string{"public_repo"}, got)

	require.NoError(t, managedtoken.FromEnv().Save("ghp_new"))
	serve()
	assert.Equal(t, []string{"repo", "admin:org"}, got)
}
