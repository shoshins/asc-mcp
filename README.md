# ASC CLI MCP

An MCP server that gives AI clients (Claude, Codex, ChatGPT, Cursor) read and write access to App Store Connect. It wraps the [App Store Connect CLI](https://github.com/rorkai/App-Store-Connect-CLI) instead of reimplementing Apple's API.

> **Status: preview.** Offline-tested; live Apple testing is in progress. Use a least-privilege API key and keep writes reversible.

**Platforms:** macOS and Linux, on amd64 and arm64. Windows is not supported.

## Install

Download a release archive. Each one bundles the server and the exact `asc` CLI it is pinned to.

```sh
VERSION=0.1.0 PLATFORM=darwin_arm64   # or darwin_amd64, linux_amd64, linux_arm64
curl -fsSLO "https://github.com/shoshins/asc-cli-mcp/releases/download/v$VERSION/asc-cli-mcp_${VERSION}_${PLATFORM}.tar.gz"
tar -xzf "asc-cli-mcp_${VERSION}_${PLATFORM}.tar.gz"
# Optional: verify the build provenance
gh attestation verify "asc-cli-mcp_${VERSION}_${PLATFORM}.tar.gz" --repo shoshins/asc-cli-mcp
```

Keep `asc-cli-mcp` and `asc` in the same directory. You can also use the container image `ghcr.io/shoshins/asc-cli-mcp` ([container docs](docs/container.md)).

## Configure

1. In App Store Connect, go to **Users and Access → Integrations → App Store Connect API → Team Keys** and create a key. Start with the **Developer** role.
2. Download the `.p8` file (you can only download it once), store it outside any repository, and run `chmod 600` on it.
3. Set:

| Variable | Value |
| --- | --- |
| `ASC_KEY_ID` | Key ID (10 characters) |
| `ASC_ISSUER_ID` | Issuer ID (UUID, shown above the key list) |
| `ASC_PRIVATE_KEY_PATH` | Absolute path to the `.p8` file |

## Connect a client

**Claude Code**
```sh
claude mcp add asc -e ASC_KEY_ID=... -e ASC_ISSUER_ID=... -e ASC_PRIVATE_KEY_PATH=/abs/AuthKey.p8 -- /abs/path/asc-cli-mcp
```

**Codex**
```sh
codex mcp add asc --env ASC_KEY_ID=... --env ASC_ISSUER_ID=... --env ASC_PRIVATE_KEY_PATH=/abs/AuthKey.p8 -- /abs/path/asc-cli-mcp
```

**Claude Desktop, Cursor and other JSON-configured clients**
```json
{
  "mcpServers": {
    "asc": {
      "command": "/abs/path/asc-cli-mcp",
      "env": {
        "ASC_KEY_ID": "...",
        "ASC_ISSUER_ID": "...",
        "ASC_PRIVATE_KEY_PATH": "/abs/AuthKey.p8"
      }
    }
  }
}
```

Then ask, for example: *"List my apps in App Store Connect."*

## Tools

| Tool | Purpose |
| --- | --- |
| `search_operations` / `describe_operation` | Find and inspect any of the ~1,300 App Store Connect API operations |
| `read_operation` | Run a GET operation |
| `prepare_write` → `execute_write` | Preview a POST/PATCH/DELETE, then run it after you approve it (single-use, 5-minute token) |
| `prepare_workflow` → `execute_workflow` | Screenshot, video and build uploads, release staging, review submission |
| `artifact_namespace` | Staging location for upload workflows |

Writes always go through a preview that you approve; the server never retries one on its own. Details: [tools](docs/tools.md), [workflows](docs/workflows.md).

## Remote (HTTP) mode

Experimental. OAuth-protected Streamable HTTP for ChatGPT and other remote clients. See [remote authentication](docs/remote-authentication.md).

## Security

- Credentials stay on your machine. Clients can't pass paths, shell commands or environment variables.
- At startup, the server checks that `asc` matches the pinned release's SHA-256.
- Report vulnerabilities privately: see [SECURITY.md](SECURITY.md).

## Roadmap

- [x] Read/write API access, typed upload and release workflows, stdio and OAuth HTTP transports
- [x] Reproducible macOS/Linux releases with build-provenance attestations; automatic upstream CLI updates
- [ ] Live verification against App Store Connect (reads, then writes)
- [ ] ChatGPT end-to-end over HTTPS with a real OAuth provider
- [ ] Homebrew tap
- [ ] Metadata directory import, media replacement, durable background operations
- [ ] Pagination helpers and Apple-specific error recovery

Detailed status: [docs/status.md](docs/status.md). Contributions: [CONTRIBUTING.md](CONTRIBUTING.md).

## License

MIT. Bundled third-party licenses are in [`licenses/`](licenses/) and in each release archive. This project is not affiliated with or endorsed by Apple or the upstream CLI project.
