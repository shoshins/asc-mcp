# ASC CLI MCP

A Model Context Protocol server for App Store Connect, backed by the [App Store Connect CLI](https://github.com/rorkai/App-Store-Connect-CLI).

**Status:** Development preview. Stdio and OAuth-protected Streamable HTTP transports are implemented and tested with fixtures. Real-provider/client integration and release verification are pending.

## Scope

- App Store Connect app information, versions, builds, metadata, localizations, screenshots and releases.
- TestFlight groups, testers, build assignment and feedback.
- Pricing, availability, subscriptions, in-app purchases and review workflows.
- Analytics, sales reporting, provisioning and other supported API resources.
- Both read and write operations, subject to the authenticated account's privileges and operation policy.

The server delegates Apple API execution to a pinned upstream CLI rather than maintaining a duplicate API client. It uses a discoverable, validated operation catalog instead of duplicating the upstream endpoint definitions.

App Store Connect UI-only features and operations unavailable to the configured API key are outside the server's guarantees. App Store Server API functionality requires separate credential and coverage evaluation.

## Local development preview

Go 1.27.5 or newer and the reviewed upstream `asc` 7.19.2 binary are required. The server checks the CLI's SHA-256 digest at startup. Use the official released binary for your platform and a team API key stored in a file readable only by its owner.

```sh
go build -o asc-cli-mcp ./cmd/asc-cli-mcp
export ASC_CLI_PATH=/absolute/path/to/asc
export ASC_KEY_ID=YOUR_KEY_ID
export ASC_ISSUER_ID=YOUR_ISSUER_ID
export ASC_PRIVATE_KEY_PATH=/absolute/path/to/AuthKey.p8
./asc-cli-mcp
```

Configure your local MCP client to launch the binary over stdio with these operator-controlled variables. No network listener is started.

| Tool | Purpose |
| --- | --- |
| `search_operations` | Search the embedded upstream catalog (50 results per page). |
| `describe_operation` | Inspect an exact method/path template and its schema. |
| `read_operation` | Call a validated GET operation, one response at a time. |
| `prepare_write` | Preview the exact method, resolved path and JSON body, without calling Apple. |
| `execute_write` | Consume a single-use, five-minute token and return the structured mutation outcome. |
| `artifact_namespace` | Return the authenticated caller's operator staging namespace. |
| `prepare_workflow` | Preview a typed media or build upload, release staging or review submission. |
| `execute_workflow` | Execute the exact approved workflow, with reconciliation guidance. |

The JSON API passthrough supports GET, POST, PATCH and DELETE. To preserve the write authorization boundary, raw JSON results are normalized and all `uploadOperations` fields (presigned mutation URLs and request headers) are removed; use the confirmed typed workflow tools for asset and build transfers. Eight specialized read endpoints (app/build performance metrics, performance overview, diagnostic logs, subscription/IAP offer-code values, sales and finance reports) are supported through fixed CLI adapters. The catalog exposes the selected adapter as `json_api` or `specialized_cli`; `json_supported` continues to describe the upstream raw JSON passthrough. Sales and finance reports are returned as UTF-8 TSV inside a JSON object; compressed artifacts are limited to 8 MiB and decoded/serialized results to the configured response limit (2 MiB by default). Large reports are rejected, not truncated. Typed, operator-staged screenshot, MP4 preview, purchase/subscription review screenshot and IPA/PKG build uploads, release staging by copying existing version localization text or applying an explicit bounded locale metadata manifest, and submission of an existing build for review are implemented. See [workflow setup](docs/workflows.md). Build packages use an operator-controlled, content-addressed staging boundary and a bounded synchronous upload/commit, without waiting for Apple processing. Metadata manifest staging generates private canonical localization files from approved fields without accepting paths, default fallbacks, clears or deletions. Durable background operations, destructive media replacement and remaining CLI-only workflows are pending. Discoverability in the catalog does not guarantee availability for the configured key or JSON transport. Write bodies must be UTF-8 JSON objects with unique member names at every level (including escaped equivalents), with a maximum nesting depth of 64. Ambiguous bodies cannot receive a confirmation; accepted body bytes are retained unchanged. The preview is not an Apple dry run: the CLI validates the detailed schema when executing. Generic `execute_write` results distinguish `cli_succeeded` (the CLI reported success, not necessarily completed Apple processing), `not_dispatched` (a pre-dispatch failure was proven), and `unknown` (the CLI could have modified remote state). A consumed token is never reusable. Inspect the supplied catalog-backed reconciliation reads, if available, and the relevant remote state before preparing another write after an unknown outcome. A collection GET is not definitive proof of a POST's outcome. If a client disconnects before receiving a result, treat the state as unknown; do not automatically retry or prepare another mutation. Obtain fresh human approval for any subsequent write.

A local development container can also be built; see [container instructions](docs/container.md). No public image is published.

## Remote development preview

HTTP mode is opt-in and requires an external OAuth authorization server. It does not issue tokens or implement login itself. Configure the authorization server to support the OAuth authorization-code flow with S256 PKCE, resource indicators, and a client registration mode supported by your MCP client. Its access tokens must use the RFC 9068 JWT access-token profile, RS256 signing, the exact MCP resource URL as an audience, and the required scopes.

In addition to the ASC variables above, configure:

```sh
export MCP_TRANSPORT=http
export MCP_PUBLIC_URL=https://mcp.example.com/mcp
export MCP_AUTH_ISSUER=https://auth.example.com/
export MCP_AUTH_JWKS_URL=https://auth.example.com/.well-known/jwks.json
export MCP_AUTH_SUBJECT=YOUR_OPERATOR_SUBJECT
export MCP_LISTEN_ADDR=127.0.0.1:8080
# Optional: restrict access to one registered OAuth client.
export MCP_AUTH_CLIENT_ID=YOUR_OAUTH_CLIENT_ID
./asc-cli-mcp
```

Use the issuer and JWKS URI from your provider's discovery document. Configure these resource-specific scopes in the authorization server:

| Scope | Capability |
| --- | --- |
| `asc:read` | Initialize the MCP connection, discover operations and read JSON API responses. |
| `asc:write` | In addition to `asc:read`, prepare and execute confirmed mutations. |

Serve the configured public URL over HTTPS through a trusted reverse proxy or tunnel; keep the underlying HTTP listener private and preserve the original Host header. The server advertises protected resource metadata at `/.well-known/oauth-protected-resource/mcp` and the root well-known path. It rejects requests with an unexpected Host or Origin and does not accept tokens in query parameters. The MCP endpoint is stateless; confirmation state stays in memory, so restart or routing to another instance invalidates pending writes. Deploy one instance for this preview.

See [remote authentication](docs/remote-authentication.md) for the trust model, configuration contract and verification limitations.

## Security

Credentials remain on the server. Clients cannot supply executable paths, shell commands, arbitrary environment variables, or credential file paths. The stdio server assumes a trusted local operator; the MCP client must enforce explicit human approval before executing a write. Tokens bind requests and prevent replay, but are not proof of human approval. The optional remote transport requires a verified OAuth access token on each request, one explicitly allowed operator subject and the applicable operation scopes. The confirmation token is bound to the verified subject and OAuth client. It still does not prove human approval. Tests use fixtures rather than live Apple credentials.

See [architecture](docs/architecture.md) for the proposed design and verification requirements.

## License

MIT. This is an independent project and is not affiliated with or endorsed by Apple or the upstream CLI project. Upstream software retains its own license and attribution.
