# Architecture

Status: development preview. The pinned CLI, stdio and authenticated Streamable HTTP transport are implemented and tested with offline fixtures. Actual OAuth-provider/client interoperability and private deployment remain unverified.

## Decision

Use an independent Go MCP adapter around the maintained upstream `asc` executable. The MCP process owns transport, discovery, authorization, confirmation, execution limits and result normalization. The upstream executable owns Apple authentication and API requests. This avoids redistributing copied API-client code and makes CLI upgrades independently testable.

Alternative approaches include wrapping an existing stdio MCP server or generating another Apple REST client. Existing implementations are useful references, but a new adapter should add clear value through the mature CLI's workflows and standardized remote access. Reassess if the adapter cannot preserve upstream behavior without duplicating it.

## Boundaries

```text
MCP client
    | stdio / authenticated Streamable HTTP
MCP transport and operation registry
    | typed requests, scoped policy, confirmation
Execution adapter
    | fixed binary, argv (no shell), bounded resources
Pinned asc CLI
    | Apple API authentication and requests
App Store Connect API
```

- Credentials and executable configuration are operator-controlled; the model never receives private key material or raw authentication state.
- A single authorized principal is supported first; multi-principal deployments must prove isolation before enabling shared access.
- No generic shell commands, arbitrary file paths, credentials retrieval, arbitrary outbound destinations, or bypass of validated operation paths. Raw API responses remove capability-bearing upload operations before returning JSON, so read-only tools cannot disclose these presigned mutation URLs and headers.
- Provide dedicated workflow tools where semantics or multi-step behavior matter. Expose a small searchable catalog and typed executor for remaining supported public API operations. Bind method, path parameters, query and body to a validated catalog entry; do not treat a raw URL or method as authoritative.
- Read/write is the product's target, not an artificially read-only tool subset. Separate operation capabilities from authentication. Authorize every call and assign accurate MCP read-only/destructive/idempotency annotations. High-impact changes use a bounded, expiring confirmation bound to the exact operation and input; retry does not imply approval.
- Use structured CLI results and stable error categories; cap output, enforce deadline/concurrency, redact secrets, and distinguish HTTP errors and partial success. Never retry non-idempotent writes blindly.
- Apple API role and supported endpoints determine actual authority. Document unsupported UI-only operations, privileged account/contract functions, and separately authenticated App Store Server APIs.
- Remote deployment must validate issuer, expiry, resource audience, subject, operation scopes and authentication discovery with OAuth-compatible clients; no anonymous tool listing or invocation. Require TLS or a secure tunnel, secure operator configuration and a non-root bounded runtime.

## Compatibility proof

Pin an upstream release with reviewed checksum and license; use the published CLI's JSON output, authenticated API passthrough, confirmation semantics, and supported platform binaries. Verify argument syntax from the release rather than its main branch or old examples. Test default network targets, failure behavior, environment inheritance, path validation, cancellation, and response limits. Do not execute Apple mutations with production credentials in tests.

## Current implementation

The server exposes five schema-backed tools for searchable discovery, exact schema inspection, one-page JSON reads, write previews and one-time write execution. Three additional tools expose the caller's artifact staging namespace, typed workflow previews and one-time workflow execution. Media, build upload, release staging and review workflows use the same principal-bound confirmation store as API writes; their tokens cannot be exchanged between tool families. Workflow failures may be partial and return reconciliation reads rather than authorizing retries. The catalog is loaded from the pinned CLI at startup instead of maintaining a second endpoint index. Each search entry reports whether the JSON passthrough can handle it and identifies the selected adapter. A single-use token stores the exact prepared request for five minutes; the client must obtain user approval before using it. After dispatch, generic mutations return a structured CLI success, proven pre-dispatch failure or unknown remote outcome. Reconciliation suggestions are limited to exact GET templates in the loaded catalog; no retry is automatic, and disconnects before result delivery require inspection of remote state. The token itself is not an authorization credential or proof of human approval. The server is single-operator and must not be used as an unauthenticated remote service. The optional HTTP listener uses independent stateless MCP requests, verified RFC 9068 access tokens, a configured issuer/resource/subject, trusted JWKS, per-tool scopes and client-bound confirmation tokens. See [remote authentication](remote-authentication.md).

The reviewed release contains 1,342 indexed operations, of which eight use specialized non-JSON adapters. The sales and finance adapters launch a dedicated subprocess with a hard per-file limit of 8 MiB, fixed private paths and a pinned executable. The parent bounds gzip expansion and JSON serialization to the response limit and removes the temporary workspace. No report artifact path is returned to clients. Catalog and schema compatibility are verified without making Apple API requests. Actual availability and results depend on Apple API access and permissions.

## Verification

| Area | Required evidence |
| --- | --- |
| Backend | Version/checksum validation, deterministic mock executable, structured success/error and cancellation tests |
| Tool coverage | App info, versions, builds, localization, TestFlight, assets, pricing, IAP/subscriptions, releases, reviews, analytics, provisioning and supported catalog operations |
| Write safety | Unauthorized write denied; authorized read/write supported; consequential confirmation bound to exact inputs; replay, stale confirmation and cross-principal rejection |
| Remote | MCP initialize/list/call over HTTP, real issuer configuration, invalid issuer/audience/expiry/scope/subject rejection, isolation, CSRF/origin policy where applicable |
| Credentials | No key material in args, logs, output or network redirects; no access to operator credentials through tools |
| Packaging | Reproducible build, pinned dependencies, tests, license and secret scans, SBOM and container vulnerability scan |
| Deployment | No public host ports, authenticated tunnel, least privilege, bounded resources, tested rollback |

No release or live deployment is considered verified until its acceptance checks actually pass.
