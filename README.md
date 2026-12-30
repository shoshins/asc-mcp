# App Store Connect MCP

[![CI](https://github.com/shoshins/asc-mcp/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/shoshins/asc-mcp/actions/workflows/ci.yml)
[![Quality Gate](https://sonarcloud.io/api/project_badges/measure?project=shoshins_asc-mcp&metric=alert_status)](https://sonarcloud.io/summary/new_code?id=shoshins_asc-mcp)
[![Security](https://sonarcloud.io/api/project_badges/measure?project=shoshins_asc-mcp&metric=security_rating)](https://sonarcloud.io/summary/new_code?id=shoshins_asc-mcp)
[![Maintainability](https://sonarcloud.io/api/project_badges/measure?project=shoshins_asc-mcp&metric=sqale_rating)](https://sonarcloud.io/summary/new_code?id=shoshins_asc-mcp)
[![Reliability](https://sonarcloud.io/api/project_badges/measure?project=shoshins_asc-mcp&metric=reliability_rating)](https://sonarcloud.io/summary/new_code?id=shoshins_asc-mcp)
![CodeRabbit Pull Request Reviews](https://img.shields.io/coderabbit/prs/github/shoshins/asc-mcp?utm_source=oss&utm_medium=github&utm_campaign=shoshins%2Fasc-mcp&labelColor=171717&color=FF570A&link=https%3A%2F%2Fcoderabbit.ai&label=CodeRabbit+Reviews)

Connect AI agents (Claude, Codex, ChatGPT, Cursor) to App Store Connect through MCP: read anything in the API, and make changes you approve one request at a time.

## Choose how to run it

| | Local or your own server (this page) | Cloudflare Worker ([worker/](worker/)) |
| --- | --- | --- |
| Best for | Claude Code, Codex, Cursor, Claude Desktop | ChatGPT, claude.ai, any remote MCP client |
| Runs | On your Mac or Linux machine, or a VPS | On your Cloudflare account, **free plan** |
| Built on | The [App Store Connect CLI](https://github.com/rorkai/App-Store-Connect-CLI) | [appstore-connect-sdk](https://github.com/isaced/appstore-connect-sdk) |
| Reads and approved writes | Yes | Yes |
| Uploads (screenshots, videos, builds), release staging | Yes | No |
| Sign-in | Local process; OAuth for remote mode | GitHub, limited to accounts you list |

**Want it in ChatGPT or claude.ai without running anything?** [Deploy the Worker to Cloudflare for free](worker/).

The rest of this page covers the local server. **Platforms:** macOS and Linux, on amd64 and arm64. Windows is not supported.

## Install

Download a release archive. Each one bundles the server and the exact `asc` CLI it is pinned to.

```sh
VERSION=0.1.0 PLATFORM=darwin_arm64   # or darwin_amd64, linux_amd64, linux_arm64
curl -fsSLO "https://github.com/shoshins/asc-mcp/releases/download/v$VERSION/asc-mcp_${VERSION}_${PLATFORM}.tar.gz"
tar -xzf "asc-mcp_${VERSION}_${PLATFORM}.tar.gz"
# Optional: verify the build provenance
gh attestation verify "asc-mcp_${VERSION}_${PLATFORM}.tar.gz" --repo shoshins/asc-mcp
```

Keep `asc-mcp` and `asc` in the same directory. You can also use the container image `ghcr.io/shoshins/asc-mcp` ([container docs](docs/container.md)).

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
claude mcp add asc -e ASC_KEY_ID=... -e ASC_ISSUER_ID=... -e ASC_PRIVATE_KEY_PATH=/abs/AuthKey.p8 -- /abs/path/asc-mcp
```

**Codex**
```sh
codex mcp add asc --env ASC_KEY_ID=... --env ASC_ISSUER_ID=... --env ASC_PRIVATE_KEY_PATH=/abs/AuthKey.p8 -- /abs/path/asc-mcp
```

**Claude Desktop, Cursor and other JSON-configured clients**
```json
{
  "mcpServers": {
    "asc": {
      "command": "/abs/path/asc-mcp",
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

OAuth-protected Streamable HTTP for ChatGPT and other remote clients. Requires an external OAuth provider. See [remote authentication](docs/remote-authentication.md).

## Security

- Credentials stay on your machine. Clients can't pass paths, shell commands or environment variables.
- At startup, the server checks that `asc` matches the pinned release's SHA-256.
- Report vulnerabilities privately: see [SECURITY.md](SECURITY.md).

## Code quality

The code is analyzed on [SonarQube Cloud](https://sonarcloud.io/project/overview?id=shoshins_asc-mcp) for security, reliability and maintainability, covering both the Go server and the Worker.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

MIT. Bundled third-party licenses are in [`licenses/`](licenses/) and in each release archive. This project is not affiliated with or endorsed by Apple, the upstream CLI project or appstore-connect-sdk.
