# Implementation status

## Current development preview

- Pinned upstream ASC CLI 7.19.2 with platform-specific SHA-256 verification.
- Bounded, isolated CLI execution with validated operator configuration, JSON output, deadlines and output limits.
- Official MCP Go SDK 1.9.1, with committed dependency checksums.
- Stdio server: search and describe the local schema catalog, read a JSON API operation, prepare a mutation, execute its single-use confirmation.
- Catalog compatibility: 1,342 indexed operations in the reviewed release; 1,334 use the JSON API passthrough, eight use specialized performance, offer-code or report CLI commands.
- Automated fixture tests for argument construction, environment isolation, malformed input, output bounds, write confirmation and token replay/expiry. Released-binary smoke test reads only the offline schema with a dummy credential file.
- OAuth-protected stateless Streamable HTTP with exact resource audience, issuer, subject, signature, expiry and operation-scope checks, and OAuth client-bound confirmation tokens.
- Offline HTTP tests with a generated RSA key, TLS JWKS fixture and the official MCP client; resource metadata, denial cases, authorized reads/writes and cross-client confirmation isolation, including typed workflow scope checks, namespace binding, token refresh, cross-tool rejection, replay prevention and uncertain-outcome reconciliation.
- Bounded JWKS refresh with sanitized failure/recovery logs, whole-snapshot replacement, a 15-minute maximum age, and signing-key operation restrictions.
- Local container build recipe with pinned build image digest and checksum-verified upstream CLI, non-root scratch runtime, read-only filesystem guidance and an offline stdio smoke test in CI.
- File-backed sales and finance report adapters with fixed output paths, subprocess file-size limits, bounded gzip decoding, JSON-wrapped TSV and isolated cleanup.
- Typed media and prebuilt IPA/PKG uploads, release staging by copying existing version localization text or applying a bounded explicit locale manifest, and review submission with a principal-bound operator staging namespace, content-addressed artifacts, expiration, private invocation snapshots, shared one-time confirmation and reconciliation guidance.
- Generic confirmed writes expose structured CLI success, proven pre-dispatch failure or unknown remote outcome, with catalog-backed reconciliation hints and no token reuse. Offline protocol and process fixtures exercise failures before and after dispatch.
- Raw API output strips capability-bearing `uploadOperations` fields recursively for read and write results; regression tests cover nested data, escaped keys, duplicate parent keys and exact JSON numbers.
- Container packaging collects root-level license and notice files from linked wrapper Go modules. CI includes Git history secret scanning, automated attribution-trailer checks, Go package-level vulnerability analysis, a same-toolchain wrapper reproducibility check, native Linux/amd64 and Linux/arm64 container smoke tests and image vulnerability gates with architecture-specific CycloneDX SBOM artifacts. Release verification remains pending.
- Updated `golang.org/x/sys` to the fixed version for GO-2026-5024, a Windows-only advisory outside the current supported platforms.
- Mutation previews reject duplicate JSON object members (including escaped equivalents), invalid UTF-8, trailing data and excessive nesting before confirmation or dispatch. Valid request bytes are preserved; regression fixtures exercise local and authenticated HTTP preparation.
- Metadata manifest staging validates canonical locale/field mappings, unique JSON member names and basic text/URL constraints before confirmation. Generates only private canonical localization files with no default fallback, clears or deletion flag; offline fixtures exercise the exact approved manifest, file permissions and fixed CLI arguments.
- Release pipeline: tag-driven macOS/Linux (amd64, arm64) archives bundling the digest-verified upstream CLI, byte-reproducible packaging, SHA-256 checksums, build-provenance attestations and a multi-arch GHCR image.
- Upstream CLI pin is bumped automatically (5-day cooldown, full CI on the exact commit, auto-merge for minor/patch). Dependabot covers Go modules, the build image and GitHub Actions.
- First live read-only App Store Connect call verified locally over stdio (team API key, empty account). No live writes, uploads or real-provider login yet.

## Remaining work

1. Configure a compatible real OAuth provider/client and validate its end-to-end authorization flow over a private HTTPS tunnel before any production use.
2. Metadata settings/asset-directory import, durable checkpoint recovery, explicit media replacement workflows, other CLI-only capabilities, large-transfer acceptance and durable background operation status.
3. Further Apple-specific error classification, durable reconciliation, explicit response pagination and operation coverage review against the pinned release.
4. Verify full release reproducibility, review third-party license obligations (including the upstream CLI's transitive dependencies), restore compatible Go call-graph vulnerability analysis and complete release artifact/SBOM verification; client integration documentation.
5. Authorized staging verification and release review. Never use production mutations as automated tests.

The server remains a private development preview. Deployment configuration and credentials do not belong in this repository.
