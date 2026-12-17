#!/usr/bin/env python3
"""Local live read-only test against App Store Connect.

Loads ./.env (KEY=VALUE), validates it without printing secret values,
builds the server, and performs read-only MCP calls over stdio.
Never calls write tools.

Usage: python3 scripts/local-read-test.py [operation_id]
Default operation: GET /v1/apps (limit 5).
"""
import json
import os
import re
import stat
import subprocess
import sys
import tempfile

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))


def load_env(path):
    env = {}
    with open(path) as f:
        for line in f:
            line = line.strip()
            if not line or line.startswith("#") or "=" not in line:
                continue
            k, v = line.split("=", 1)
            env[k.strip()] = v.strip()
    return env


def check(env):
    problems = []
    if not re.fullmatch(r"[A-Za-z0-9]{10}", env.get("ASC_KEY_ID", "")):
        problems.append("ASC_KEY_ID: need exactly 10 letters/digits")
    if not re.fullmatch(r"[0-9A-Fa-f]{8}(-[0-9A-Fa-f]{4}){3}-[0-9A-Fa-f]{12}", env.get("ASC_ISSUER_ID", "")):
        problems.append("ASC_ISSUER_ID: need a UUID")
    key = env.get("ASC_PRIVATE_KEY_PATH", "")
    if not os.path.isabs(key) or not os.path.isfile(key):
        problems.append("ASC_PRIVATE_KEY_PATH: must be an absolute path to an existing file")
    else:
        mode = stat.S_IMODE(os.stat(key).st_mode)
        if mode & 0o077:
            problems.append(f"key file mode {oct(mode)}: run chmod 600 on it")
        with open(key) as f:
            if "BEGIN PRIVATE KEY" not in f.readline():
                problems.append("key file: not a PEM private key (.p8)")
    cli = env.get("ASC_CLI_PATH", "")
    if not os.path.isabs(cli) or not os.access(cli, os.X_OK):
        problems.append("ASC_CLI_PATH: must be an absolute path to the asc executable")
    return problems


def main():
    env_path = os.path.join(ROOT, ".env")
    if not os.path.exists(env_path):
        sys.exit(".env not found in repo root")
    env = load_env(env_path)
    # Allow repo-relative paths (e.g. secrets/AuthKey_X.p8); the server needs absolute ones.
    for k in ("ASC_PRIVATE_KEY_PATH", "ASC_CLI_PATH"):
        if env.get(k) and not os.path.isabs(env[k]):
            env[k] = os.path.join(ROOT, env[k])
    problems = check(env)
    if problems:
        print("Fix .env:\n  " + "\n  ".join(problems))
        sys.exit(1)
    print(".env: OK (values not shown)")

    op = sys.argv[1] if len(sys.argv) > 1 else "GET /v1/apps"
    if not op.upper().startswith("GET "):
        sys.exit("read test only accepts GET operations")

    with tempfile.TemporaryDirectory() as tmp:
        binary = os.path.join(tmp, "asc-cli-mcp")
        subprocess.run(["go", "build", "-o", binary, "./cmd/asc-cli-mcp"], cwd=ROOT, check=True)

        child_env = {k: v for k, v in os.environ.items() if not k.startswith(("ASC_", "MCP_"))}
        child_env.update(env)
        proc = subprocess.Popen([binary], stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                                stderr=subprocess.PIPE, env=child_env, text=True)

        def send(msg):
            proc.stdin.write(json.dumps(msg) + "\n")
            proc.stdin.flush()

        def recv(want_id):
            for line in proc.stdout:
                m = json.loads(line)
                if m.get("id") == want_id:
                    return m
            err = proc.stderr.read()
            sys.exit(f"server exited early: {err.strip()[:500]}")

        send({"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {
            "protocolVersion": "2025-06-18", "capabilities": {},
            "clientInfo": {"name": "local-read-test", "version": "0"}}})
        info = recv(1)["result"]["serverInfo"]
        send({"jsonrpc": "2.0", "method": "notifications/initialized"})
        print(f"server: {info['name']} {info['version']}")

        args = {"operation_id": op}
        if op == "GET /v1/apps":
            args["query"] = {"limit": "5"}
        send({"jsonrpc": "2.0", "id": 2, "method": "tools/call",
              "params": {"name": "read_operation", "arguments": args}})
        resp = recv(2)
        proc.stdin.close()
        proc.wait(timeout=10)

        if "error" in resp:
            print("protocol error:", json.dumps(resp["error"])[:800])
            sys.exit(1)
        result = resp["result"]
        if result.get("isError"):
            print("tool error:", json.dumps(result.get("content"))[:800])
            sys.exit(1)
        data = result.get("structuredContent", {})
        body = data
        if isinstance(data, dict) and isinstance(data.get("json"), str):
            body = json.loads(data["json"])
        if os.environ.get("SHOW_SHAPE"):
            def shape(x, d=0):
                if isinstance(x, dict):
                    return {k: shape(v, d + 1) for k, v in x.items()} if d < 2 else "{...}"
                if isinstance(x, list):
                    return f"list[{len(x)}]"
                return type(x).__name__
            print("shape:", json.dumps(shape(body)))
            if isinstance(body, dict):
                print("meta:", json.dumps(body.get("meta")))
        items = body.get("data") if isinstance(body, dict) else None
        if isinstance(items, list):
            print(f"OK: {op} returned {len(items)} item(s)")
            for it in items:
                print(f"  - {it.get('type')} {it.get('id')}")
        else:
            print("OK: response keys:", list(data.keys()) if isinstance(data, dict) else type(data))


if __name__ == "__main__":
    main()
