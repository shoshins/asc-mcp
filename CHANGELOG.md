# Changelog

All notable changes to this project are documented here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project uses [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added

- MCP server over stdio and OAuth-protected Streamable HTTP, wrapping App Store Connect CLI 7.19.2.
- Discovery and execution of the CLI's App Store Connect API catalog: reads, plus confirmed POST/PATCH/DELETE writes with single-use, caller-bound tokens.
- Typed workflows: screenshot and video preview uploads, review screenshots, IPA/PKG build upload, release staging, review submission.
- Specialized adapters for performance metrics, diagnostics, offer codes, sales and finance reports.
- Release archives for macOS and Linux (amd64, arm64) bundling the digest-verified upstream CLI, with SHA-256 checksums and build-provenance attestations; multi-arch container image on GHCR.
- `--version` flag. The server uses the `asc` next to its own executable when `ASC_CLI_PATH` is not set.
- Automatic upstream CLI version bumps and Dependabot updates, each merged only after CI passes.
- Cloudflare Worker (`worker/`, npm package `@shoshins/asc-mcp`): App Store Connect tools for remote MCP clients on the Workers free plan, with GitHub sign-in limited to listed accounts, a consent page per client, and two-step confirmed writes.
