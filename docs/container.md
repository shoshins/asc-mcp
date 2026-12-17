# Container development preview

Build locally with Docker BuildKit:

```sh
docker build --platform linux/amd64 -t asc-cli-mcp:dev .
```

Use `linux/arm64` on ARM hosts. The image contains the two statically linked
executables, trust certificates, timezone data, upstream license notices and
root-level notices for the wrapper's linked Go modules,
with no shell or package manager. The build image is pinned by its manifest digest, and the upstream CLI release is checksum-verified.
The process runs as UID/GID 65532. Release tags publish this image as `ghcr.io/shoshins/asc-cli-mcp`;
CI builds and smoke-tests native Linux/amd64 and Linux/arm64 images and generates separate
CycloneDX SBOMs and high/critical image vulnerability gates for both architectures,
scans Git history for secrets, runs Go package-level vulnerability analysis and compares two wrapper
builds from different source directories with the same toolchain. The audit gates do
not establish that all third-party license obligations are satisfied or that all images
and release artifacts are reproducible. Those reviews and complete release artifact verification
remain required before distribution. Package-level analysis is intentionally conservative;
call-graph scanning is pending a scanner version compatible with the project toolchain.

Example local stdio configuration (credentials are operator-owned; do not
include them in the image or repository):

```sh
docker run --rm -i \
  --read-only --tmpfs /tmp:rw,noexec,nosuid,nodev,size=64m,mode=1777 \
  --cap-drop ALL --security-opt no-new-privileges \
  --memory=256m --pids-limit=64 \
  --mount type=bind,src=/absolute/path/AuthKey.p8,dst=/run/asc/AuthKey.p8,readonly \
  --env ASC_KEY_ID --env ASC_ISSUER_ID \
  --env ASC_PRIVATE_KEY_PATH=/run/asc/AuthKey.p8 \
  asc-cli-mcp:dev
```

For large staged artifacts, the example's 64 MiB tmpfs is deliberately too small. Provision a private disk-backed scratch volume with a hard quota, readable and writable only by UID 65532, mount it separately from the read-only staging and credential volumes, and set `TMPDIR` to its mount path. Budget for two simultaneous snapshots (up to 4 GiB each) plus CLI working files. `ASC_MCP_EXECUTION_TIMEOUT` controls the invocation deadline (default 45s, maximum 30m); ensure the reverse proxy/client deadline is compatible, or use stdio for large uploads. Do not enable unverified large remote transfers.

The mounted key must be a regular file owned and readable by UID 65532 in
the container, with no group or other permission bits. Use a dedicated
read-only secret mount; keep the original private key protected. No port is
published by default. Keep stdout reserved for the MCP protocol.

For HTTP mode, explicitly set the OAuth configuration documented in
[remote authentication](remote-authentication.md), and set
`MCP_TRANSPORT=http` and `MCP_LISTEN_ADDR=0.0.0.0:8080` inside the container.
Place the container on a private network behind a trusted HTTPS reverse proxy
or tunnel. Do not publish its unauthenticated transport directly. Do not use
real credentials until the authorized staging and OAuth integration checks
have been completed.

The container smoke test uses a dummy key file and offline MCP catalog tools.
It does not authenticate to App Store Connect.
