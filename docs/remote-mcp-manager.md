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

## Full API access

The `github_api_request` tool (toolset `api`, enabled by default) calls any REST endpoint of the
GitHub API, and GraphQL through `POST /graphql`, like `gh api`. The token's permissions are the
only limit: grant only what you want the client to be able to do.

- Requests always go to the configured GitHub host.
- It is not offered in read-only mode, and it ignores toolset and lockdown restrictions.
- Bodies are JSON, so release asset uploads (`uploads.github.com`) are not covered, and binary
  responses are omitted. Responses are cut at 200 kB.
- Actions, Dependabot and Codespaces secrets must be sent already encrypted with the repository's
  public key (libsodium sealed box); the server does not encrypt them.

The MCP Apps UI is not built here (upstream builds it in the Dockerfile).
