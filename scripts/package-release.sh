#!/bin/bash
# Builds release archives for macOS and Linux (amd64, arm64).
# Each archive bundles the server, the official upstream `asc` binary it is
# pinned to (digest-verified), and all license notices.
# Usage: scripts/package-release.sh <version> <output-dir>   (e.g. v0.1.0 dist)
set -euo pipefail
cd "$(dirname "$0")/.."

version="${1:?usage: $0 <version> <output-dir>}"
out="${2:?usage: $0 <version> <output-dir>}"
[[ "$version" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] || { echo "invalid version: $version" >&2; exit 1; }

sha256() { if command -v sha256sum >/dev/null; then sha256sum "$1"; else shasum -a 256 "$1"; fi | cut -d' ' -f1; }

asc_version="$(sed -n 's/^const Version = "\(.*\)"$/\1/p' internal/asc/runner.go)"
[[ -n "$asc_version" ]] || { echo "could not read pinned CLI version" >&2; exit 1; }
export SOURCE_DATE_EPOCH="${SOURCE_DATE_EPOCH:-$(git log -1 --format=%ct)}"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
mkdir -p "$out"
out="$(cd "$out" && pwd)"

for target in darwin/amd64:macOS_amd64 darwin/arm64:macOS_arm64 linux/amd64:linux_amd64 linux/arm64:linux_arm64; do
  platform="${target%%:*}"; asset="${target#*:}"
  goos="${platform%/*}"; goarch="${platform#*/}"
  name="asc-mcp_${version#v}_${goos}_${goarch}"
  stage="$work/$name"
  mkdir -p "$stage/licenses/go" "$stage/licenses/upstream"

  # Upstream CLI: must match the digest the server enforces at startup.
  expected="$(sed -n "s|^[[:space:]]*\"${platform}\": *\"\([0-9a-f]\{64\}\)\",\$|\1|p" internal/asc/runner.go)"
  curl --fail --silent --show-error --proto '=https' --tlsv1.2 --location --retry 2 \
    "https://github.com/rorkai/App-Store-Connect-CLI/releases/download/${asc_version}/asc_${asc_version}_${asset}" \
    --output "$stage/asc"
  actual="$(sha256 "$stage/asc")"
  [[ "$actual" == "$expected" ]] || { echo "digest mismatch for asc $asset" >&2; exit 1; }

  CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" go build -trimpath -buildvcs=false \
    -ldflags="-s -w -buildid= -X github.com/shoshins/asc-mcp/internal/server.Version=${version}" \
    -o "$stage/asc-mcp" ./cmd/asc-mcp
  CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" bash scripts/collect-go-licenses.sh "$stage/licenses/go-modules" >/dev/null
  goroot="$(go env GOROOT)"
  for f in LICENSE PATENTS; do  # Homebrew keeps these one level above GOROOT.
    if [[ -f "$goroot/$f" ]]; then cp "$goroot/$f" "$stage/licenses/go/"
    elif [[ -f "$goroot/../$f" ]]; then cp "$goroot/../$f" "$stage/licenses/go/"
    elif [[ "$f" == LICENSE ]]; then echo "Go LICENSE not found" >&2; exit 1; fi
  done
  cp licenses/* "$stage/licenses/upstream/"
  cp LICENSE README.md "$stage/"

  # Deterministic archive: sorted entries, fixed owner, mode and timestamp.
  python3 - "$work" "$name" "$out/$name.tar.gz" <<'PY'
import gzip, io, os, sys, tarfile
root, name, dest = sys.argv[1], sys.argv[2], sys.argv[3]
mtime = int(os.environ["SOURCE_DATE_EPOCH"])
buf = io.BytesIO()
with tarfile.open(fileobj=buf, mode="w", format=tarfile.PAX_FORMAT) as tar:
    paths = []
    for d, dirs, files in os.walk(os.path.join(root, name)):
        paths.append(d)
        paths.extend(os.path.join(d, f) for f in files)
    for p in sorted(paths):
        info = tar.gettarinfo(p, arcname=os.path.relpath(p, root))
        info.uid = info.gid = 0
        info.uname = info.gname = ""
        info.mtime = mtime
        executable = info.isdir() or os.path.basename(p) in ("asc", "asc-mcp")
        info.mode = 0o755 if executable else 0o644
        if info.isfile():
            with open(p, "rb") as f:
                tar.addfile(info, f)
        else:
            tar.addfile(info)
with open(dest, "wb") as raw, gzip.GzipFile(filename="", fileobj=raw, mode="wb", mtime=0) as gz:
    gz.write(buf.getvalue())
PY
  echo "built $name.tar.gz"
done

(cd "$out" && for f in asc-mcp_*.tar.gz; do printf '%s  %s\n' "$(sha256 "$f")" "$f"; done > SHA256SUMS)
cat "$out/SHA256SUMS"
