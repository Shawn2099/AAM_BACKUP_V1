# MCP support for the AAM service: research note

Status: research only, 2026-12-03. No code changed. Items marked **not verified** were not confirmed from a source.

## 1. Spec version and transports

- Latest spec revision is **2026-07-28**; its transport pages define two standard bindings: stdio and Streamable HTTP. Source: https://modelcontextprotocol.io/specification/2026-07-28/basic/transports.md
- **stdio**: the client launches the server as a subprocess; newline-delimited JSON-RPC on stdin/stdout. "The server **MUST NOT** write anything to its `stdout` that is not a valid MCP message." Logs go to stderr. Shutdown: close stdin, wait, then terminate. Source: https://modelcontextprotocol.io/specification/2026-07-28/basic/transports/stdio.md
- **Streamable HTTP**: one POST endpoint. Servers **MUST** validate `Origin` (403 if invalid) to stop DNS rebinding; "servers **SHOULD** bind only to localhost (127.0.0.1)" when running locally; "servers **SHOULD** implement proper authentication for all connections." Source: https://modelcontextprotocol.io/specification/2026-07-28/basic/transports/streamable-http.md
- 2026-07-28 removed the GET stream and protocol-level sessions. The HTTP+SSE transport (2024-11-05) is deprecated. Source: same page.

## 2. Go SDK and alternatives

| Option | Licence | Latest release | Go requirement | Protocol / transports | Fit |
|---|---|---|---|---|---|
| Official `github.com/modelcontextprotocol/go-sdk` | Apache-2.0 for new code, existing code MIT (README) | v1.9.0, marked Latest on the releases page (year not shown on page; the v1.7.0 entry is older) | `go 1.26.0` in its go.mod; our go.mod is `go 1.26.10`, so compatible | Supports spec 2026-07-28 and older versions back to 2024-11-05 (client OAuth partial for 2025-11-25). stdio via `mcp.StdioTransport`. Has `auth` and `oauthex` packages (RFC 9728 metadata). | Recommended |
| `github.com/mark3labs/mcp-go` | MIT | no release shown on the GitHub page | `go 1.25.5` in go.mod | Spec 2025-11-25; stdio, SSE, Streamable HTTP; RFC 9728 metadata helper | Alternative, older spec |

Sources: https://github.com/modelcontextprotocol/go-sdk/releases ; https://raw.githubusercontent.com/modelcontextprotocol/go-sdk/main/go.mod ; https://raw.githubusercontent.com/modelcontextprotocol/go-sdk/main/README.md ; https://github.com/mark3labs/mcp-go ; https://raw.githubusercontent.com/mark3labs/mcp-go/main/go.mod

**Windows Server 2016**: not verified. The Go install page (https://go.dev/doc/install) states no minimum Windows version, and the Go 1.24 notes (https://go.dev/doc/go1.24) show none either. Whether Go 1.26 still runs on Server 2016 must be checked in the Go 1.26 release notes. The SDK adds no Windows-specific requirement that was found. The project already targets Server 2016, so this is a check, not a blocker found.

## 3. Authentication

- **Spec authorization** (HTTP transports only): OAuth 2.1 with PKCE, RFC 9728 protected-resource metadata, RFC 8707 resource indicators, RFC 9207 issuer check. "MCP servers **MUST** validate that access tokens were issued specifically for them." "MCP servers **MUST NOT** accept or transit any other tokens." Source: https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization.md
- For stdio: "Implementations using an STDIO transport **SHOULD NOT** follow this specification, and instead retrieve credentials from the environment." Same source.
- Running a full OAuth authorization server for a local tool on a firm's server is heavy and out of scope for the owner's "simple design" rule. This is a judgement, not a sourced claim.
- **Static token** over localhost: the security guide says local servers using HTTP should "Require an authorization token" or use "unix domain sockets or other Interprocess Communication (IPC) mechanisms with restricted access." Source: https://modelcontextprotocol.io/docs/2026-07-28/tutorials/security/security_best_practices.md (section "Local MCP Server Compromise").
- Windows named pipes with an ACL are the IPC option for a Local System service. Not verified against the Go SDK (no source fetched).

## 4. How clients connect

- **Claude Code**: `claude mcp add [options] <name> -- <command> [args...]` for stdio; `claude mcp add --transport http <name> <url>` for HTTP; scopes local/project/user; `--header` for static tokens. Source: https://code.claude.com/docs/en/mcp
- **Claude Desktop, remote connectors** (claude.ai and Desktop): connections "originate from Anthropic's cloud infrastructure"; the server "must be reachable over the public internet" on port 443; "Servers hosted on a private corporate network, behind a VPN, or blocked by a firewall won't connect." Source: https://support.claude.com/en/articles/11175166-getting-started-with-custom-connectors-using-remote-mcp
  - **Consequence: an HTTP endpoint inside the firm's web server cannot be reached by the Claude Desktop remote-connector path.** It would have to be exposed to the internet, which is unacceptable.
- **Claude Desktop, local servers**: the local `claude_desktop_config.json` format was **not verified**; the support page fetched covers only packaged extensions (https://support.claude.com/en/articles/10949351-getting-started-with-local-mcp-servers-on-claude-desktop).

## 5. Two candidate designs

**A. `aam mcp` stdio subcommand.** The client launches `aam.exe mcp`. The subcommand is a thin SDK stdio server that calls the running service. It must not write logs to stdout. The client connects to the service through a restricted local channel (loopback HTTPS with a read-only token, or a named pipe with an ACL). The service side needs one new read API.
- Pro: no new network port, works with Claude Code on the server or on a support PC over RDP, aligns with the spec's own local-server guidance.
- Con: the token/pipe must be protected; the MCP client must run on a machine that can reach the service.

**B. Endpoint inside the existing web server (Streamable HTTP).**
- Pro: one process; reuses existing login roles (viewer/admin).
- Con: the existing server is HTTPS with per-person browser sessions (cookies), not OAuth. Claude Desktop remote connectors need public reachability (see section 4). Serving MCP to a local client still needs OAuth or a bearer token plus Origin checks.

**Read-only vs actions.** Read tools (status, runs, alerts, decisions list) are low risk. "Run now" already exists as `POST /trigger/{job}` (admin, fresh login); "verify now" has no route yet. Actions should be admin-only, need a fresh login or a confirmation step, and be audited (the owner's rule: every action in the audit trail, P38).

## 6. Security risks and mitigations

- **Data leaving the firm**: tool results go to an AI provider's cloud. File names are client data. Mitigation: return counts, status, timestamps and sizes by default; file names only behind an explicit setting; redact paths. The provider's retention terms were **not verified** (check the owner's contract).
- **Prompt injection** from file names and log text: a file named as an instruction could steer the agent. The spec security guide does not cover this (it covers local servers and tokens). Mitigation (judgement): return only whitelisted fields, length-limit and strip control characters, mark text as data, keep action tools behind confirmation.
- **Token theft**: a static token in a file or in a client config is readable by any local user with access. Mitigation: ACL the token file to Administrators/SYSTEM, short-lived or rotatable, never in URLs (the spec forbids query-string tokens for OAuth: https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization.md).
- **DNS rebinding / local CSRF** on an HTTP endpoint: validate Origin, bind 127.0.0.1 (streamable-http page).
- **Stdout pollution** breaks stdio: never log to stdout (stdio page).
- **Scope**: give the MCP token read-only scope; a separate admin-scope token for actions (security guide, Scope Minimization).

## 7. Estimated code size (judgement, not measured)

- Design A: `aam mcp` subcommand with about 4–6 read tools, a service read API, token/pipe handling and tests: roughly 600–900 lines of Go, plus a new dependency on the SDK (`go get` at build time, not run here).
- Design B: about 700–1,000 lines, plus OAuth or bearer-token handling and Origin checks.

## Recommendation

Build **design A**: an `aam mcp` stdio subcommand using the official go-sdk (v1.9.0 or the version pinned at build time), calling the running service over a loopback-only channel protected by a read-only token in an ACL-restricted file (or a named pipe). Start with read-only tools that return no file names by default. Add "run now" later as an admin-only, audited tool. Do not expose an internet-reachable endpoint.

Open items (not verified): Go 1.26 on Server 2016; Claude Desktop local config format; AI provider data-retention terms; SDK API details for stdio tool registration (check the SDK README/examples before build).
