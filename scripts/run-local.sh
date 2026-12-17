#!/bin/bash
# Launches the MCP server over stdio with credentials from the repo's .env.
# Used by local MCP clients (Codex, Claude Code) so their configs hold no secrets.
# Build first: go build -o bin/asc-cli-mcp ./cmd/asc-cli-mcp
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
env_file="$root/.env"
[ -f "$env_file" ] || { echo ".env not found in $root" >&2; exit 1; }

while IFS= read -r line || [ -n "$line" ]; do
  line="${line%$'\r'}"
  case "$line" in ''|'#'*) continue ;; esac
  [[ "$line" == *=* ]] || continue
  key="${line%%=*}"; val="${line#*=}"
  [[ "$key" =~ ^(ASC|MCP)_[A-Z_]+$ ]] || continue
  # Resolve repo-relative paths; the server requires absolute ones.
  if [[ "$key" == *_PATH && -n "$val" && "$val" != /* ]]; then val="$root/$val"; fi
  export "$key=$val"
done < "$env_file"

exec "$root/bin/asc-cli-mcp"
