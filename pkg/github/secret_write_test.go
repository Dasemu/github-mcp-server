package github

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/github/github-mcp-server/v2/internal/toolsnaps"
	"github.com/github/github-mcp-server/v2/pkg/translations"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/nacl/box"
)

func Test_SecretWrite(t *testing.T) {
	tool := SecretWrite(translations.NullTranslationHelper)
	require.NoError(t, toolsnaps.Test(tool.Tool.Name, tool.Tool))

	public, private, err := box.GenerateKey(rand.Reader)
	require.NoError(t, err)
	var sent map[string]any
	client := mustNewGHClient(t, MockHTTPClientWithHandlers(map[string]http.HandlerFunc{
		"GET /repos/{owner}/{repo}/actions/secrets/public-key": mockResponse(t, http.StatusOK,
			map[string]any{"key_id": "k1", "key": base64.StdEncoding.EncodeToString(public[:])}),
		"PUT /repos/{owner}/{repo}/actions/secrets/{name}": func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&sent)
			w.WriteHeader(http.StatusCreated)
		},
	}))
	deps := BaseDeps{Client: client}
	call := func(path string) bool {
		request := createMCPRequest(map[string]any{"path": path, "value": "hunter2"})
		result, err := tool.Handler(deps)(ContextWithDeps(context.Background(), deps), &request)
		require.NoError(t, err)
		return result.IsError
	}

	require.False(t, call("/repos/o/r/actions/secrets/TOKEN"))
	assert.Equal(t, "k1", sent["key_id"])
	sealed, err := base64.StdEncoding.DecodeString(sent["encrypted_value"].(string))
	require.NoError(t, err)
	opened, ok := box.OpenAnonymous(nil, sealed, public, private)
	require.True(t, ok)
	assert.Equal(t, "hunter2", string(opened))

	for _, path := range []string{"/repos/o/r", "//evil.example/secrets/A", "/repos/o/r/actions/secrets/A?x=1", "https://evil.example/secrets/A"} {
		assert.True(t, call(path), path)
	}
}
