package github

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"

	"github.com/github/github-mcp-server/v2/pkg/inventory"
	"github.com/github/github-mcp-server/v2/pkg/scopes"
	"github.com/github/github-mcp-server/v2/pkg/translations"
	"github.com/github/github-mcp-server/v2/pkg/utils"
	"github.com/google/go-github/v92/github"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/crypto/nacl/box"
)

// secretPathPattern matches the API path of one secret: repository,
// environment, organization or user, for Actions, Dependabot and Codespaces.
var secretPathPattern = regexp.MustCompile(`^(/[^?#]+/secrets)/[A-Za-z_][A-Za-z0-9_]*$`)

// SecretWrite creates or updates a secret, encrypting its value the way the
// GitHub API requires.
func SecretWrite(t translations.TranslationHelperFunc) inventory.ServerTool {
	outputSchema := &jsonschema.Schema{
		Type: "object",
		Properties: map[string]*jsonschema.Schema{
			"response": {Type: "string", Description: "HTTP status and response body"},
		},
		Required: []string{"response"},
	}
	return typedGovernanceTool(secretWriteLegacy(t), outputSchema, func(raw []byte, _ map[string]json.RawMessage) (APIRequestOutput, error) {
		return APIRequestOutput{Response: string(raw)}, nil
	})
}

func secretWriteLegacy(t translations.TranslationHelperFunc) inventory.ServerTool {
	return NewTool(
		ToolsetMetadataAPI,
		mcp.Tool{
			Name: "github_secret_write",
			Description: t("TOOL_GITHUB_SECRET_WRITE_DESCRIPTION",
				"Create or update an Actions, Dependabot or Codespaces secret from its plain value; the server encrypts it. "+
					"List and delete secrets with github_api_request."),
			Annotations: &mcp.ToolAnnotations{
				Title:           t("TOOL_GITHUB_SECRET_WRITE_TITLE", "Create or update a secret"),
				ReadOnlyHint:    false,
				DestructiveHint: new(true),
			},
			InputSchema: &jsonschema.Schema{
				Type: "object",
				Properties: map[string]*jsonschema.Schema{
					"path": {
						Type: "string",
						Description: "API path of the secret, e.g. '/repos/OWNER/REPO/actions/secrets/NAME', " +
							"'/repos/OWNER/REPO/environments/ENV/secrets/NAME' or '/orgs/ORG/dependabot/secrets/NAME'",
					},
					"value": {Type: "string", Description: "Plain secret value"},
					"visibility": {
						Type:        "string",
						Enum:        []any{"all", "private", "selected"},
						Description: "Required for organization secrets",
					},
					"selected_repository_ids": {
						Type:        "array",
						Items:       &jsonschema.Schema{Type: "number"},
						Description: "Repositories that can read the secret (organization or user secrets)",
					},
				},
				Required: []string{"path", "value"},
			},
		},
		// No scope is required up front: GitHub enforces the token's permissions.
		scopes.NoScopes(),
		func(ctx context.Context, deps ToolDependencies, _ *mcp.CallToolRequest, args map[string]any) (*mcp.CallToolResult, any, error) {
			path, err := RequiredParam[string](args, "path")
			if err != nil {
				return utils.NewToolResultError(err.Error()), nil, nil
			}
			match := secretPathPattern.FindStringSubmatch(path)
			if match == nil {
				return utils.NewToolResultError("path must be the path of a secret, ending in /secrets/NAME"), nil, nil
			}
			secretPath, err := apiRelativePath(path)
			if err != nil {
				return utils.NewToolResultError(err.Error()), nil, nil
			}
			keyPath, err := apiRelativePath(match[1] + "/public-key")
			if err != nil {
				return utils.NewToolResultError(err.Error()), nil, nil
			}
			value, err := RequiredParam[string](args, "value")
			if err != nil {
				return utils.NewToolResultError(err.Error()), nil, nil
			}

			client, err := deps.GetClient(ctx)
			if err != nil {
				return nil, nil, fmt.Errorf("failed to get GitHub client: %w", err)
			}
			keyID, encrypted, err := sealSecret(ctx, client, keyPath, value)
			if err != nil {
				return utils.NewToolResultError(err.Error()), nil, nil
			}

			body := map[string]any{"encrypted_value": encrypted, "key_id": keyID}
			for _, field := range []string{"visibility", "selected_repository_ids"} {
				if v, ok := args[field]; ok {
					body[field] = v
				}
			}
			req, err := client.NewRequest(ctx, http.MethodPut, secretPath, body)
			if err != nil {
				return utils.NewToolResultError(err.Error()), nil, nil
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

// sealSecret encrypts value for the public key served at keyPath (libsodium
// sealed box) and returns the key ID with the base64 ciphertext.
func sealSecret(ctx context.Context, client *github.Client, keyPath, value string) (string, string, error) {
	req, err := client.NewRequest(ctx, http.MethodGet, keyPath, nil)
	if err != nil {
		return "", "", err
	}
	resp, err := client.BareDo(req)
	if err != nil {
		return "", "", fmt.Errorf("failed to get the public key: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	var publicKey struct {
		KeyID string `json:"key_id"`
		Key   string `json:"key"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAPIResponseBytes)).Decode(&publicKey); err != nil {
		return "", "", fmt.Errorf("failed to read the public key: %w", err)
	}
	raw, err := base64.StdEncoding.DecodeString(publicKey.Key)
	if err != nil || len(raw) != 32 {
		return "", "", errors.New("GitHub returned an invalid public key")
	}
	sealed, err := box.SealAnonymous(nil, []byte(value), (*[32]byte)(raw), rand.Reader)
	if err != nil {
		return "", "", fmt.Errorf("failed to encrypt the value: %w", err)
	}
	return publicKey.KeyID, base64.StdEncoding.EncodeToString(sealed), nil
}
