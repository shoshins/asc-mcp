# Contributing

Issues and pull requests are welcome. For anything larger than a small fix, open an issue first to agree on the approach.

## Setup

Requirements: Go (version in `go.mod`), macOS or Linux.

```sh
go vet ./...
go test -race ./...
go build -o bin/asc-mcp ./cmd/asc-mcp
```

To also run the compatibility test against the real pinned CLI (offline, no credentials):

```sh
ASC_TEST_CLI_PATH=/abs/path/to/asc go test -run TestPinnedCLISchema ./internal/asc
```

For the Cloudflare Worker (`worker/`), with Node.js 24:

```sh
cd worker && npm ci && npm run check
```

## Rules

- **No live Apple mutations in tests.** Tests use fixtures; never use production credentials or data in tests, examples or issues.
- **No secrets in the repository.** Keep `.env` and `.p8` files local (they are gitignored). CI scans the full history for secrets.
- **Keep the security boundaries.** Clients must not gain the ability to pass paths, shell commands, environment variables or credentials. Every write keeps its preview → explicit approval → single-use confirmation flow.
- Run `gofmt`, `go vet` and the tests before pushing. CI runs them on macOS and Linux (amd64 and arm64), plus container, vulnerability and license checks.
- Update `CHANGELOG.md` under **Unreleased** for user-visible changes.

## Upstream CLI version

The bundled `asc` version and its SHA-256 digests are pinned in `internal/asc/runner.go` and `Dockerfile`. Don't edit them by hand; run `scripts/bump-asc.sh <version>`. A scheduled workflow does this automatically.

## Releases

Maintainers tag `vX.Y.Z` on `main`. The release workflow runs CI, then publishes the archives, checksums, container image and provenance attestations.

The Worker package is versioned separately: bump `worker/package.json` and tag `worker-vX.Y.Z`. That workflow runs CI and publishes to npm with provenance.
