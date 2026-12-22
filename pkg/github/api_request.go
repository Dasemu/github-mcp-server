package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/github/github-mcp-server/v2/pkg/inventory"
	"github.com/github/github-mcp-server/v2/pkg/scopes"
	"github.com/github/github-mcp-server/v2/pkg/translations"
	"github.com/github/github-mcp-server/v2/pkg/utils"
	"github.com/google/go-github/v92/github"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// maxAPIResponseBytes bounds the response body returned to the client.
const maxAPIResponseBytes = 200_000

var apiMethods = []string{
	http.MethodGet, http.MethodHead, http.MethodPost,
	http.MethodPut, http.MethodPatch, http.MethodDelete,
}

// APIRequestOutput is the structured result of github_api_request.
type APIRequestOutput struct {
	Response string `json:"response"`
}

// APIRequest calls any endpoint of the configured GitHub API, for the
// operations that have no dedicated tool. The token's permissions are the only
// limit on what it can do.
func APIRequest(t translations.TranslationHelperFunc) inventory.ServerTool {
	outputSchema := &jsonschema.Schema{
		Type: "object",
		Properties: map[string]*jsonschema.Schema{
			"response": {Type: "string", Description: "HTTP status, pagination links and response body"},
		},
		Required: []string{"response"},
	}
	return typedGovernanceTool(apiRequestLegacy(t), outputSchema, func(raw []byte, _ map[string]json.RawMessage) (APIRequestOutput, error) {
		return APIRequestOutput{Response: string(raw)}, nil
	})
}

func apiRequestLegacy(t translations.TranslationHelperFunc) inventory.ServerTool {
	methods := make([]any, len(apiMethods))
	for i, method := range apiMethods {
		methods[i] = method
	}
	return NewTool(
		ToolsetMetadataAPI,
		mcp.Tool{
			Name: "github_api_request",
			Description: t("TOOL_GITHUB_API_REQUEST_DESCRIPTION",
				"Call any GitHub REST API endpoint (or GraphQL with POST /graphql), like 'gh api'. "+
					"Use it for operations without a dedicated tool, such as deploy keys, secrets, webhooks or repository settings. "+
					"Endpoints are documented at https://docs.github.com/rest."),
			Annotations: &mcp.ToolAnnotations{
				Title:           t("TOOL_GITHUB_API_REQUEST_TITLE", "Call the GitHub API"),
				ReadOnlyHint:    false,
				DestructiveHint: new(true),
			},
			InputSchema: &jsonschema.Schema{
				Type: "object",
				Properties: map[string]*jsonschema.Schema{
					"method": {Type: "string", Enum: methods, Description: "HTTP method"},
					"path": {
						Type:        "string",
						Description: "API path with optional query string, e.g. '/repos/OWNER/REPO/keys?per_page=100'. Full URLs are rejected.",
					},
					"body": {Description: "JSON request body"},
					"accept": {
						Type:        "string",
						Description: "Accept header, e.g. 'application/vnd.github.diff'. Default: application/vnd.github.v3+json.",
					},
				},
				Required: []string{"method", "path"},
			},
		},
		// No scope is required up front: GitHub enforces the token's permissions.
		scopes.NoScopes(),
		func(ctx context.Context, deps ToolDependencies, _ *mcp.CallToolRequest, args map[string]any) (*mcp.CallToolResult, any, error) {
			method, err := RequiredParam[string](args, "method")
			if err != nil {
				return utils.NewToolResultError(err.Error()), nil, nil
			}
			method = strings.ToUpper(method)
			if !slices.Contains(apiMethods, method) {
				return utils.NewToolResultError(fmt.Sprintf("unsupported method: %q", method)), nil, nil
			}
			path, err := RequiredParam[string](args, "path")
			if err != nil {
				return utils.NewToolResultError(err.Error()), nil, nil
			}
			relative, err := apiRelativePath(path)
			if err != nil {
				return utils.NewToolResultError(err.Error()), nil, nil
			}
			accept, err := OptionalParam[string](args, "accept")
			if err != nil {
				return utils.NewToolResultError(err.Error()), nil, nil
			}

			client, err := deps.GetClient(ctx)
			if err != nil {
				return nil, nil, fmt.Errorf("failed to get GitHub client: %w", err)
			}
			req, err := client.NewRequest(ctx, method, relative, args["body"])
			if err != nil {
				return utils.NewToolResultError(err.Error()), nil, nil
			}
			if accept != "" {
				req.Header.Set("Accept", accept)
			}

			resp, err := client.BareDo(req)
			if resp == nil || resp.Response == nil {
				return utils.NewToolResultError(fmt.Sprintf("request failed: %v", err)), nil, nil
			}
			defer func() { _ = resp.Body.Close() }()
			return apiResult(resp, err), nil, nil
		},
	)
}

// apiRelativePath turns an absolute API path into a reference relative to the
// API base URL, rejecting anything that could point at another host.
func apiRelativePath(path string) (string, error) {
	invalid := fmt.Errorf("path must be an API path starting with a single '/', got %q", path)
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.Contains(path, `\`) {
		return "", invalid
	}
	relative := strings.TrimPrefix(path, "/")
	u, err := url.Parse(relative)
	if err != nil || u.Scheme != "" || u.Host != "" {
		return "", invalid
	}
	return relative, nil
}

// apiResult renders the status, pagination links and body of a response.
func apiResult(resp *github.Response, requestErr error) *mcp.CallToolResult {
	var body []byte
	var accepted *github.AcceptedError
	if errors.As(requestErr, &accepted) {
		body = accepted.Raw
	} else {
		body, _ = io.ReadAll(io.LimitReader(resp.Body, maxAPIResponseBytes+1))
	}

	var out strings.Builder
	fmt.Fprintf(&out, "HTTP %d\n", resp.StatusCode)
	if link := resp.Header.Get("Link"); link != "" {
		fmt.Fprintf(&out, "Link: %s\n", link)
	}

	truncated := len(body) > maxAPIResponseBytes
	if truncated {
		body = body[:maxAPIResponseBytes]
	}
	switch {
	case bytes.IndexByte(body, 0) >= 0:
		out.WriteString("\n[binary response omitted]")
	case len(body) > 0:
		out.WriteString("\n" + strings.ToValidUTF8(string(body), ""))
	}
	if truncated {
		out.WriteString("\n[response truncated: narrow the request or paginate]")
	}

	// 202 Accepted surfaces as an error in go-github but is a success.
	if resp.StatusCode >= http.StatusBadRequest {
		if len(body) == 0 && requestErr != nil {
			out.WriteString("\n" + requestErr.Error())
		}
		return utils.NewToolResultError(out.String())
	}
	return utils.NewToolResultText(out.String())
}
