#!/usr/bin/env bash
# Collect root-level license and notice files from the linked Go modules.
set -euo pipefail

if [[ $# != 1 ]]; then
  echo "Usage: collect-go-licenses.sh OUTPUT_DIRECTORY" >&2
  exit 1
fi

destination=$1
mkdir -p "$destination"
modules=$(mktemp)
trap 'rm -f "$modules"' EXIT
go list -deps -f '{{if .Module}}{{if not .Module.Main}}{{.Module.Path}}|{{.Module.Version}}|{{.Module.Dir}}{{end}}{{end}}' ./cmd/asc-cli-mcp |
  sed '/^$/d' | LC_ALL=C sort -u > "$modules"

if [[ ! -s "$modules" ]]; then
  echo "No linked external Go modules found" >&2
  exit 1
fi

printf 'module\tversion\n' > "$destination/manifest.tsv"
shopt -s nullglob
while IFS='|' read -r module version directory; do
  if [[ -z "$module" || -z "$version" || ! -d "$directory" ]]; then
    echo "Unresolved Go module metadata" >&2
    exit 1
  fi
  target="$destination/$module@$version"
  mkdir -p "$target"
  found=false
  for file in "$directory"/LICENSE* "$directory"/LICENCE* "$directory"/COPYING*; do
    if [[ -f "$file" ]]; then
      cp "$file" "$target/"
      found=true
    fi
  done
  if [[ "$found" != true ]]; then
    echo "Missing root-level license for $module@$version" >&2
    exit 1
  fi
  for file in "$directory"/NOTICE* "$directory"/PATENTS* "$directory"/COPYRIGHT* "$directory"/AUTHORS*; do
    if [[ -f "$file" ]]; then
      cp "$file" "$target/"
    fi
  done
  printf '%s\t%s\n' "$module" "$version" >> "$destination/manifest.tsv"
done < "$modules"
