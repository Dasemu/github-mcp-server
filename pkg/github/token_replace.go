package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"

	ghcontext "github.com/github/github-mcp-server/v2/pkg/context"
	"github.com/github/github-mcp-server/v2/pkg/inventory"
	"github.com/github/github-mcp-server/v2/pkg/managedtoken"
	"github.com/github/github-mcp-server/v2/pkg/scopes"
	"github.com/github/github-mcp-server/v2/pkg/translations"
	"github.com/github/github-mcp-server/v2/pkg/utils"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TokenReplace stores a new GitHub token for the server to use. It never calls
// GitHub with the current token, so it works after that one has expired.
func TokenReplace(t translations.TranslationHelperFunc) inventory.ServerTool {
	outputSchema := &jsonschema.Schema{
		Type: "object",
		Properties: map[string]*jsonschema.Schema{
			"response": {Type: "string", Description: "Owner and expiration of the new token"},
		},
		Required: []string{"response"},
	}
	return typedGovernanceTool(tokenReplaceLegacy(t), outputSchema, func(raw []byte, _ map[string]json.RawMessage) (APIRequestOutput, error) {
		return APIRequestOutput{Response: string(raw)}, nil
	})
}

func tokenReplaceLegacy(t translations.TranslationHelperFunc) inventory.ServerTool {
	return NewTool(
		ToolsetMetadataAPI,
		mcp.Tool{
			Name: "github_token_replace",
			Description: t("TOOL_GITHUB_TOKEN_REPLACE_DESCRIPTION",
				"Replace the GitHub token this server uses, for example when it is about to expire or has expired. "+
					"The new token is checked against GitHub before it replaces the current one. "+
					"Only use a token the user gave you for this purpose."),
			Annotations: &mcp.ToolAnnotations{
				Title:           t("TOOL_GITHUB_TOKEN_REPLACE_TITLE", "Replace the GitHub token"),
				ReadOnlyHint:    false,
				DestructiveHint: new(true),
			},
			InputSchema: &jsonschema.Schema{
				Type: "object",
				Properties: map[string]*jsonschema.Schema{
					"token": {Type: "string", Description: "New GitHub personal access token"},
				},
				Required: []string{"token"},
			},
		},
		// No scope: it must work when the current token is no longer valid.
		scopes.NoScopes(),
		func(ctx context.Context, deps ToolDependencies, _ *mcp.CallToolRequest, args map[string]any) (*mcp.CallToolResult, any, error) {
			store := managedtoken.FromEnv()
			if store == nil || !managedtoken.FromGateway(ctx) {
				return utils.NewToolResultError("token replacement is not configured on this server"), nil, nil
			}
			token, err := RequiredParam[string](args, "token")
			if err != nil {
				return utils.NewToolResultError(err.Error()), nil, nil
			}
			probe := &http.Request{Header: http.Header{"Authorization": {"Bearer " + token}}}
			tokenType, token, err := utils.ParseAuthorizationHeader(probe)
			if err != nil {
				return utils.NewToolResultError("that is not a GitHub token"), nil, nil
			}

			client, err := deps.GetClient(ghcontext.WithTokenInfo(ctx, &ghcontext.TokenInfo{Token: token, TokenType: tokenType}))
			if err != nil {
				return nil, nil, fmt.Errorf("failed to get GitHub client: %w", err)
			}
			user, resp, err := client.Users.Get(ctx, "")
			if resp != nil {
				defer func() { _ = resp.Body.Close() }()
			}
			if err != nil {
				return utils.NewToolResultError("GitHub rejected the new token; the current one is unchanged"), nil, nil
			}
			if owner := os.Getenv(managedtoken.OwnerEnv); owner != "" && !strings.EqualFold(owner, user.GetLogin()) {
				return utils.NewToolResultError(fmt.Sprintf("the new token belongs to %q, not %q; nothing changed", user.GetLogin(), owner)), nil, nil
			}
			if err := store.Save(token); err != nil {
				return utils.NewToolResultError(err.Error()), nil, nil
			}

			expiration := resp.Header.Get("github-authentication-token-expiration")
			if expiration == "" {
				expiration = "none"
			}
			return utils.NewToolResultText(fmt.Sprintf("token replaced: owner %s, expiration %s", user.GetLogin(), expiration)), nil, nil
		},
	)
}
