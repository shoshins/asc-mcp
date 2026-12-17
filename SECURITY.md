# Security policy

## Reporting a vulnerability

Please report vulnerabilities privately using GitHub's **[Report a vulnerability](https://github.com/shoshins/asc-cli-mcp/security/advisories/new)** form (Security tab → Advisories). Don't open a public issue.

Include the affected version, the transport (stdio or HTTP), steps to reproduce and the impact. Never include real App Store Connect keys, tokens or customer data; use placeholders.

You can expect an acknowledgement within 7 days. Fixes are released as patch versions and disclosed in a GitHub security advisory once a fix is available.

## Supported versions

During the preview (0.x), only the latest release receives security fixes.

## Scope

In scope:

- The MCP server in this repository: authorization, write confirmation and replay protection, CLI invocation and environment isolation, artifact staging, output filtering, the HTTP/OAuth resource server.
- The release pipeline and published artifacts (archives, container image, attestations).

Out of scope (report to the respective project):

- Vulnerabilities in the upstream [App Store Connect CLI](https://github.com/rorkai/App-Store-Connect-CLI/security) or in Apple's App Store Connect API.
- Issues that require an attacker who already controls the operator's machine, the `.p8` key or the OAuth provider.
- Actions an AI client takes after a human approved the exact write preview.

## Design notes for reviewers

The trust model is described in [docs/architecture.md](docs/architecture.md) and [docs/remote-authentication.md](docs/remote-authentication.md). In short: credentials stay with the operator, clients can't supply paths, commands or environment variables, the bundled CLI is verified by SHA-256 at startup, and every write needs a single-use confirmation bound to the exact request and caller.
