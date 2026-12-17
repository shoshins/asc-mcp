# ASC CLI MCP

A Model Context Protocol server for App Store Connect, backed by the [App Store Connect CLI](https://github.com/rorkai/App-Store-Connect-CLI).

**Status:** Development preview. Stdio transport and schema-backed JSON API tools are implemented; authenticated remote transport, non-JSON operation adapters and release packaging are pending.

## Scope

- App Store Connect app information, versions, builds, metadata, localizations, screenshots and releases.
- TestFlight groups, testers, build assignment and feedback.
- Pricing, availability, subscriptions, in-app purchases and review workflows.
- Analytics, sales reporting, provisioning and other supported API resources.
- Both read and write operations, subject to the authenticated account's privileges and operation policy.

The server delegates Apple API execution to a pinned upstream CLI rather than maintaining a duplicate API client. It uses a discoverable, validated operation catalog instead of duplicating the upstream endpoint definitions.

App Store Connect UI-only features and operations unavailable to the configured API key are outside the server's guarantees. App Store Server API functionality requires separate credential and coverage evaluation.

## Local development preview

Go 1.25 or newer and the reviewed upstream `asc` 7.19.2 binary are required. The server checks the CLI's SHA-256 digest at startup. Use the official released binary for your platform and a team API key stored in a file readable only by its owner.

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
| `execute_write` | Consume a single-use, five-minute token for the prepared request. |

The JSON API passthrough supports GET, POST, PATCH and DELETE; it does not cover upstream's non-JSON endpoints, upload workflows or CLI-only operations. Discoverability in the catalog does not guarantee availability for the configured key or JSON transport. The preview is not an Apple dry run: the CLI validates the detailed schema when executing. After an ambiguous failure, inspect the current state before preparing another write.

## Security

Credentials remain on the server. Clients cannot supply executable paths, shell commands, arbitrary environment variables, or credential file paths. The stdio server assumes a trusted local operator; the MCP client must enforce explicit human approval before executing a write. Tokens bind requests and prevent replay, but are not proof of human approval. Remote transport is not enabled until its authentication and authorization boundary is implemented. Tests use fixtures rather than live Apple credentials.

See [architecture](docs/architecture.md) for the proposed design and verification requirements.

## License

MIT. This is an independent project and is not affiliated with or endorsed by Apple or the upstream CLI project. Upstream software retains its own license and attribution.
