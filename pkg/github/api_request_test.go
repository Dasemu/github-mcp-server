package github

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/github/github-mcp-server/v2/internal/toolsnaps"
	"github.com/github/github-mcp-server/v2/pkg/translations"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_APIRequest(t *testing.T) {
	tool := APIRequest(translations.NullTranslationHelper)
	require.NoError(t, toolsnaps.Test(tool.Tool.Name, tool.Tool))

	var gotBody, gotAccept, gotQuery string
	client := mustNewGHClient(t, MockHTTPClientWithHandlers(map[string]http.HandlerFunc{
		"POST /repos/{owner}/{repo}/keys": func(w http.ResponseWriter, r *http.Request) {
			raw, _ := io.ReadAll(r.Body)
			gotBody, gotAccept, gotQuery = string(raw), r.Header.Get("Accept"), r.URL.RawQuery
			mockResponse(t, http.StatusCreated, map[string]any{"id": 1})(w, r)
		},
		"GET /repos/{owner}/{repo}": mockResponse(t, http.StatusNotFound, map[string]any{"message": "Not Found"}),
	}))
	deps := BaseDeps{Client: client}
	call := func(args map[string]any) (bool, string) {
		request := createMCPRequest(args)
		result, err := tool.Handler(deps)(ContextWithDeps(context.Background(), deps), &request)
		require.NoError(t, err)
		if result.IsError {
			return true, getErrorResult(t, result).Text
		}
		return false, getTextResult(t, result).Text
	}

	isError, text := call(map[string]any{"method": "post", "path": "/repos/o/r/keys?x=1", "body": map[string]any{"key": "k"}, "accept": "application/json"})
	require.False(t, isError, text)
	assert.Contains(t, text, "HTTP 201")
	assert.Contains(t, text, `"id":1`)
	assert.Equal(t, "application/json", gotAccept)
	assert.Equal(t, "x=1", gotQuery)
	var sent map[string]any
	require.NoError(t, json.Unmarshal([]byte(gotBody), &sent))
	assert.Equal(t, map[string]any{"key": "k"}, sent)

	isError, text = call(map[string]any{"method": "GET", "path": "/repos/o/r"})
	assert.True(t, isError)
	assert.Contains(t, text, "HTTP 404")
	assert.Contains(t, text, "Not Found")

	// Nothing may leave the configured API host.
	for _, path := range []string{"https://evil.example/x", "//evil.example/x", "/https://evil.example", `/\evil.example`, "repos/o/r", "/repos/../x"} {
		isError, text = call(map[string]any{"method": "GET", "path": path})
		assert.True(t, isError, "%s: %s", path, text)
	}

	isError, _ = call(map[string]any{"method": "TRACE", "path": "/x"})
	assert.True(t, isError)
}
