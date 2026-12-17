# CLI execution boundary

The initial adapter targets App Store Connect CLI [7.19.2](https://github.com/rorkai/App-Store-Connect-CLI/releases/tag/7.19.2). Published executable SHA-256 digests are pinned for Linux and macOS (amd64 and arm64).

The MCP server uses the official [Go SDK v1.9.1](https://github.com/modelcontextprotocol/go-sdk/releases/tag/v1.9.1) for stdio and authenticated Streamable HTTP.

The operator supplies a fixed absolute executable path and a separate private team API key file. The executable must be mounted read-only in production. Each invocation uses a temporary working/home directory and an explicit environment, with upstream telemetry disabled. Request bodies travel via stdin. Results are bounded JSON, and CLI stderr is never returned to clients.

The execution boundary supports catalog-backed reads and confirmed writes, specialized non-JSON adapters, and typed media and review submission workflows. Artifact-backed workflows accept only operator-staged, content-addressed files in the verified principal's namespace and use private invocation snapshots. See [architecture](architecture.md) and [remote authentication](remote-authentication.md). Fixture and offline release compatibility tests do not contact Apple. Real OAuth-provider/client interoperability and private deployment remain unverified.
