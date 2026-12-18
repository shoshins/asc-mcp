#!/bin/bash
# Re-pins the upstream App Store Connect CLI to a new release.
# Usage: scripts/bump-asc.sh <version>   (e.g. 7.20.0)
# Updates the version and the per-platform SHA-256 digests everywhere they are
# pinned, taken from the upstream release's published checksums file.
set -euo pipefail
cd "$(dirname "$0")/.."

new="${1:?usage: $0 <version>}"
[[ "$new" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "invalid version: $new" >&2; exit 1; }
old="$(sed -n 's/^const Version = "\(.*\)"$/\1/p' internal/asc/runner.go)"
[[ -n "$old" ]] || { echo "could not read current version" >&2; exit 1; }
[[ "$old" != "$new" ]] || { echo "already pinned to $new"; exit 0; }

sums="$(curl --fail --silent --show-error --proto '=https' --tlsv1.2 --location --retry 2 \
  "https://github.com/rorkai/App-Store-Connect-CLI/releases/download/${new}/asc_${new}_checksums.txt")"

files=(internal/asc/runner.go Dockerfile README.md docs/backend.md docs/workflows.md)

for pair in linux/amd64:linux_amd64 linux/arm64:linux_arm64 darwin/amd64:macOS_amd64 darwin/arm64:macOS_arm64; do
  platform="${pair%%:*}"; asset="${pair#*:}"
  old_digest="$(sed -n "s|^[[:space:]]*\"${platform}\": *\"\([0-9a-f]\{64\}\)\",\$|\1|p" internal/asc/runner.go)"
  new_digest="$(awk -v f="asc_${new}_${asset}" '$2==f {print $1}' <<<"$sums")"
  [[ "$old_digest" =~ ^[0-9a-f]{64}$ ]] || { echo "missing current digest for $platform" >&2; exit 1; }
  [[ "$new_digest" =~ ^[0-9a-f]{64}$ ]] || { echo "upstream checksum missing for $asset" >&2; exit 1; }
  for f in "${files[@]}"; do
    [[ -f "$f" ]] && sed -i.bak "s/${old_digest}/${new_digest}/g" "$f" && rm -f "$f.bak"
  done
done

old_re="${old//./\\.}"
for f in "${files[@]}"; do
  [[ -f "$f" ]] && sed -i.bak "s/${old_re}/${new}/g" "$f" && rm -f "$f.bak"
done

grep -q "const Version = \"${new}\"" internal/asc/runner.go
echo "Pinned App Store Connect CLI ${old} -> ${new}"
