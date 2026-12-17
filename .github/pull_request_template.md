## What and why

## Checklist

- [ ] `go vet ./...` and `go test -race ./...` pass
- [ ] No credentials, real Apple data or live mutations in code, tests or docs
- [ ] Security boundaries preserved (no client-supplied paths, commands, env or credentials; writes keep preview → approval → single-use confirmation)
- [ ] `CHANGELOG.md` updated for user-visible changes
