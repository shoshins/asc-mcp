# ASC CLI MCP

A Model Context Protocol server for App Store Connect, backed by the [App Store Connect CLI](https://github.com/rorkai/App-Store-Connect-CLI).

**Status:** Initial architecture and implementation planning. No executable release is available yet.

## Scope

- App Store Connect app information, versions, builds, metadata, localizations, screenshots and releases.
- TestFlight groups, testers, build assignment and feedback.
- Pricing, availability, subscriptions, in-app purchases and review workflows.
- Analytics, sales reporting, provisioning and other supported API resources.
- Both read and write operations, subject to the authenticated account's privileges and operation policy.

The server delegates Apple API execution to a pinned upstream CLI rather than maintaining a duplicate API client. It will support stdio and Streamable HTTP with a small collection of typed workflow tools and a discoverable, validated operation catalog.

App Store Connect UI-only features and operations unavailable to the configured API key are outside the server's guarantees. App Store Server API functionality requires separate credential and coverage evaluation.

## Security

Credentials remain on the server. Clients cannot supply executable paths, shell commands, arbitrary environment variables, or credential file paths. Remote connections require authenticated and authorized access; consequential mutations require operation-specific confirmation and do not run automatically during testing.

See [architecture](docs/architecture.md) for the proposed design and verification requirements.

## License

MIT. This is an independent project and is not affiliated with or endorsed by Apple or the upstream CLI project. Upstream software retains its own license and attribution.
