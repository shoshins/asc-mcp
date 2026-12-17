"""Exercise the packaged stdio server without network or Apple credentials."""

import json
from pathlib import Path
import selectors
import subprocess
import tempfile


def request(proc, message):
    proc.stdin.write((json.dumps(message) + "\n").encode())
    proc.stdin.flush()
    with selectors.DefaultSelector() as selector:
        selector.register(proc.stdout, selectors.EVENT_READ)
        if not selector.select(timeout=30):
            raise RuntimeError("MCP response timed out")
        result = json.loads(proc.stdout.readline())
    assert result["id"] == message["id"], result
    assert "error" not in result, result
    return result["result"]


def main():
    assert subprocess.check_output(
        ["docker", "image", "inspect", "--format", "{{.Config.User}}", "asc-cli-mcp:ci"],
        text=True,
    ).strip() == "65532:65532"
    with tempfile.TemporaryDirectory() as directory:
        key = Path(directory) / "fixture.p8"
        key.write_text("Offline fixture; not a private key.\n")
        subprocess.run(["sudo", "chown", "65532:65532", str(key)], check=True)
        subprocess.run(["sudo", "chmod", "0400", str(key)], check=True)
        name = "asc-cli-mcp-smoke"
        command = [
            "docker", "run", "--rm", "-i", "--name", name,
            "--network", "none", "--read-only",
            "--tmpfs", "/tmp:rw,noexec,nosuid,nodev,size=64m,mode=1777",
            "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
            "--memory", "256m", "--pids-limit", "64",
            "--mount", f"type=bind,src={key},dst=/run/asc/fixture.p8,readonly",
            "--env", "ASC_KEY_ID=TESTKEY123",
            "--env", "ASC_ISSUER_ID=00000000-0000-0000-0000-000000000000",
            "--env", "ASC_PRIVATE_KEY_PATH=/run/asc/fixture.p8",
            "asc-cli-mcp:ci",
        ]
        proc = subprocess.Popen(command, stdin=subprocess.PIPE, stdout=subprocess.PIPE)
        try:
            init = request(proc, {
                "jsonrpc": "2.0", "id": 1, "method": "initialize",
                "params": {
                    "protocolVersion": "2025-11-25",
                    "capabilities": {},
                    "clientInfo": {"name": "container-smoke", "version": "1"},
                },
            })
            assert "serverInfo" in init
            proc.stdin.write(b'{"jsonrpc":"2.0","method":"notifications/initialized"}\n')
            proc.stdin.flush()
            tools = request(proc, {"jsonrpc": "2.0", "id": 2, "method": "tools/list"})
            assert {tool["name"] for tool in tools["tools"]} >= {
                "search_operations", "describe_operation", "read_operation",
                "artifact_namespace", "prepare_workflow", "execute_workflow",
                "prepare_write", "execute_write",
            }
            result = request(proc, {
                "jsonrpc": "2.0", "id": 3, "method": "tools/call",
                "params": {"name": "search_operations", "arguments": {"query": "apps"}},
            })
            assert not result.get("isError"), result
            proc.stdin.close()
            assert proc.wait(timeout=15) == 0
            print("Offline MCP container smoke test passed")
        finally:
            if proc.poll() is None:
                subprocess.run(["docker", "rm", "-f", name], check=False)
                proc.kill()
                proc.wait()


if __name__ == "__main__":
    main()
