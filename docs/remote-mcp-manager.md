# Running under remote-mcp-manager

[remote-mcp-manager](https://github.com/Dasemu/remote-mcp-manager) builds this repo with Nixpacks
(`nixpacks.toml`) and runs `github-mcp-server http`. Install it from the repo URL with the default
port/host variable names and path `/mcp`.

Settings (`.env.example`):

- `MCP_AUTH_TOKEN`: a GitHub personal access token. The manager replaces the client's
  `Authorization` header with it, so clients authenticate against the manager only. Anyone who can
  call the installation acts on GitHub with this token: keep the installation's authentication on
  and give the token only the repositories and permissions you need.
- `GITHUB_TOOLSETS`, `GITHUB_READ_ONLY`, `GITHUB_LOG_TOOL_CALLS`: optional, same meaning as in the
  upstream [server configuration](server-configuration.md).

## Renewing the token

Set `GITHUB_TOKEN_FILE` (for example `/data/token`, on a host volume mounted at `/data`) and
`GITHUB_TOKEN_OWNER` (your login). `github_token_replace` then checks a new token against GitHub and
stores it, encrypted with a key derived from `MCP_AUTH_TOKEN`. From then on the server uses it for
the manager's requests, also after `MCP_AUTH_TOKEN`'s token has expired.

- Changing `MCP_AUTH_TOKEN` in the panel (and redeploying) discards the stored token.
- Classic (`ghp_`) and fine-grained (`github_pat_`) tokens are both accepted. With a classic token the
  tool list is filtered by its scopes, re-read on every request; reconnect the client to refresh it.
- A token passed to the tool goes through the client and its conversation history.
- `--enable-command-logging` would log it; leave it off.

## Full API access

The `github_api_request` tool (toolset `api`, enabled by default) calls any REST endpoint of the
GitHub API, and GraphQL through `POST /graphql`, like `gh api`. The token's permissions are the
only limit: grant only what you want the client to be able to do.

- Requests always go to the configured GitHub host.
- It is not offered in read-only mode, and it ignores toolset and lockdown restrictions.
- Bodies are JSON, so release asset uploads (`uploads.github.com`) are not covered, and binary
  responses are omitted. Responses are cut at 200 kB.
- Create or update Actions, Dependabot and Codespaces secrets with `github_secret_write`, which
  encrypts the value with the scope's public key before sending it. The plain value still goes
  through the client and its model, so do not use it for values they must not see.

The MCP Apps UI is not built here (upstream builds it in the Dockerfile).
