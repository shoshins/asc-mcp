# Remote authentication

## Trust model

The MCP server is an OAuth resource server, not an authorization server. Use a maintained external provider; do not implement a login flow in the CLI adapter. Operator configuration fixes the HTTPS issuer, resource URL, trusted JWKS URI and one allowed user subject. The optional OAuth client ID pins access further. The operator must ensure the JWKS URI belongs to the configured issuer and that the provider issues resource-bound access tokens for the allowed subject only after authorized consent.

The resource server verifies RFC 9068 JWT access tokens using RS256 and trusted RSA signing keys (at least 2048 bits). It rejects other token types and signing algorithms, missing required claims, invalid signatures, unexpected issuer/audience/subject/client, invalid time claims or tokens with a lifetime above 24 hours. It does not accept ID tokens, opaque tokens or provider-specific JWT profiles. Use a short access-token lifetime. JWKS is loaded on startup, refreshed on access after five minutes or when an unknown key ID is encountered, and never followed through redirects. Refresh attempts are limited to one every 30 seconds. A failed refresh logs a sanitized warning; a previously verified snapshot is usable for at most 15 minutes after its last successful load. A successful refresh replaces all previous keys, including revoked keys. JWTs remain subject to expiry. Only public RSA signing keys are accepted, and any advertised key operations must include verification.

## Protocol

- The MCP endpoint is the exact public HTTPS resource URL with path `/mcp`. The private HTTP listener defaults to `127.0.0.1:8080`.
- Public resource metadata advertises the authorization server, resource and scopes. Authorization failures return a Bearer challenge carrying the metadata URL.
- The external provider must publish RFC 8414 or OpenID Connect discovery metadata, support authorization-code plus S256 PKCE, resource indicator propagation (RFC 8707), and a supported client registration mechanism.
- Each MCP POST is authenticated independently. The server uses stateless Streamable HTTP JSON responses, without standalone SSE streams or reusable MCP session identifiers.
- All tools require `asc:read`; both write tools additionally require `asc:write`. Tool descriptors advertise OAuth scopes, and insufficient-scope tool results carry a reauthorization challenge. The Apple key's role remains a separate authority boundary.
- A write confirmation is bound to the exact immutable request and a principal derived from the verified issuer, subject and OAuth client ID. Another client, an expired token, a read-only token, or a replay cannot execute it. Refreshing an access token for the same principal preserves pending confirmations.
- The client must obtain explicit human approval of the preview before execution. The confirmation token is a replay and request-integrity control, not independent evidence of human consent.
- The public Host must be preserved by a trusted TLS proxy. Requests with unexpected Host or Origin are denied. No forwarded header controls issuer, audience or principal. Only Authorization-header bearer tokens are supported.

## Operational boundaries

The development preview supports one operator and one server instance. It has no user database, token issuer, token introspection endpoint or distributed confirmation storage. Do not expose the underlying listener directly to the internet. Configure proxy-level request and connection limits, and monitor authorization failures and JWKS refresh health. Production provider selection, OAuth client registration, HTTPS tunnel, least-privilege Apple credentials and end-to-end client testing are separate deployment tasks.

## Verification

Offline tests use generated signing keys, a local TLS JWKS fixture, a mock Apple backend and the official MCP client over HTTP. They cover metadata/challenges, signature and claims validation, scope enforcement, Host/Origin restrictions, read/write execution, client isolation, token expiry and replay rejection. No live Apple credentials, external OAuth provider, production mutation or public deployment are used.

References: [MCP authorization](https://modelcontextprotocol.io/specification/2025-11-25/basic/authorization), [RFC 9068](https://www.rfc-editor.org/rfc/rfc9068), [RFC 9728](https://www.rfc-editor.org/rfc/rfc9728), [OpenAI plugin authentication](https://developers.openai.com/plugins/build/auth).
