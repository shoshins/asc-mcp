// Registers the App Store Connect tools on a real MCP server and lists them over
// the Streamable HTTP protocol, checking schemas and safety annotations.
import { createMcpHandler, McpServer } from "@modelcontextprotocol/server";
import { expect, it } from "vitest";
import { registerAscTools, type PendingWriteStore } from "../src/tools";

it("lists App Store Connect tools with correct annotations", async () => {
  const handler = createMcpHandler(() => {
    const server = new McpServer({ name: "test", version: "0" });
    registerAscTools(server, { credentials: {}, store: {} as PendingWriteStore, owner: () => "user-1" });
    return server;
  });
  const post = (body: unknown) =>
    handler.fetch(
      new Request("http://localhost/mcp", {
        method: "POST",
        headers: { "content-type": "application/json", accept: "application/json, text/event-stream" },
        body: JSON.stringify(body),
      }),
    );
  const read = async (res: Response) => {
    const text = await res.text();
    const json = text.startsWith("{") ? text : text.split("\n").find((l) => l.startsWith("data: "))!.slice(6);
    return JSON.parse(json);
  };

  await post({
    jsonrpc: "2.0",
    id: 1,
    method: "initialize",
    params: { protocolVersion: "2025-06-18", capabilities: {}, clientInfo: { name: "t", version: "0" } },
  });
  const list = await read(await post({ jsonrpc: "2.0", id: 2, method: "tools/list", params: {} }));
  const tools = Object.fromEntries(list.result.tools.map((t: { name: string }) => [t.name, t]));
  expect(Object.keys(tools).sort()).toEqual([
    "asc_describe_operation",
    "asc_execute_write",
    "asc_prepare_write",
    "asc_read",
    "asc_search_operations",
  ]);
  expect(tools.asc_execute_write.annotations.destructiveHint).toBe(true);
  expect(tools.asc_read.annotations.readOnlyHint).toBe(true);
  expect(tools.asc_prepare_write.inputSchema.properties.body.type).toBe("string");

  const found = await read(
    await post({ jsonrpc: "2.0", id: 3, method: "tools/call", params: { name: "asc_search_operations", arguments: { query: "ciBuildRuns" } } }),
  );
  expect(JSON.parse(found.result.content[0].text).operations.length).toBeGreaterThan(0);
});
