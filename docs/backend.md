# CLI execution boundary

The initial adapter targets App Store Connect CLI [7.19.2](https://github.com/rorkai/App-Store-Connect-CLI/releases/tag/7.19.2). Published executable SHA-256 digests are pinned for Linux and macOS (amd64 and arm64).

The proposed MCP SDK is [Go SDK v1.9.1](https://github.com/modelcontextprotocol/go-sdk/releases/tag/v1.9.1). Transport integration follows the execution boundary.

The operator supplies a fixed absolute executable path and a separate private team API key file. The executable must be mounted read-only in production. Each invocation uses a temporary working/home directory and an explicit environment, with upstream telemetry disabled. Request bodies travel via stdin. Results are bounded JSON, and CLI stderr is never returned to clients.

This increment includes typed app reads and a group-creation write adapter. The write adapter is deliberately not exposed to MCP clients until the authorization and confirmation layer is implemented. Unit tests use local fake executables; they do not contact Apple. It is not a deployable server.
