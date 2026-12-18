// Live, read-only check against App Store Connect. Skipped unless ASC_LIVE_ENV
// points to a KEY=VALUE file with ASC_KEY_ID, ASC_ISSUER_ID and
// ASC_PRIVATE_KEY_PATH. Never executes a write.
import { readFileSync } from "node:fs";
import { dirname, isAbsolute, join } from "node:path";
import { expect, it } from "vitest";
import { registerAscTools } from "../src/tools";

const envFile = process.env.ASC_LIVE_ENV;

it.skipIf(!envFile)("reads App Store Connect and prepares (not executes) a write", async () => {
  const vars = Object.fromEntries(
    readFileSync(envFile!, "utf8")
      .split("\n")
      .filter((l: string) => /^[A-Z_]+=/.test(l))
      .map((l: string) => [l.slice(0, l.indexOf("=")), l.slice(l.indexOf("=") + 1).trim()]),
  );
  const keyPath = isAbsolute(vars.ASC_PRIVATE_KEY_PATH) ? vars.ASC_PRIVATE_KEY_PATH : join(dirname(envFile!), vars.ASC_PRIVATE_KEY_PATH);
  const kv = new Map<string, string>();
  const options = {
    credentials: { keyId: vars.ASC_KEY_ID, issuerId: vars.ASC_ISSUER_ID, privateKey: readFileSync(keyPath, "utf8") },
    store: {
      put: async (k: string, v: string) => void kv.set(k, v),
      get: async (k: string) => (kv.has(k) ? JSON.parse(kv.get(k)!) : null),
      delete: async (k: string) => void kv.delete(k),
    },
    owner: () => "user-1",
  };

  const tools = new Map<string, (args: unknown) => Promise<{ isError?: boolean; content: { text: string }[] }>>();
  const server = { registerTool: (name: string, _cfg: unknown, handler: never) => void tools.set(name, handler) };
  registerAscTools(server as never, options);
  const call = async (name: string, args: unknown) => {
    const r = await tools.get(name)!(args);
    return { isError: !!r.isError, value: JSON.parse(r.content[0].text) };
  };

  const apps = await call("asc_read", { operation_id: "GET /v1/apps", query: { limit: "5" } });
  expect(apps.isError).toBe(false);
  expect(apps.value.meta.paging).toBeDefined();

  const ci = await call("asc_read", { operation_id: "GET /v1/ciProducts", query: { limit: "5" } });
  expect(ci.isError).toBe(false);

  const missing = await call("asc_read", { operation_id: "GET /v1/apps/{id}", ids: ["0"] });
  expect(missing.isError).toBe(true);
  expect(missing.value.status).toBe(404);

  const prepared = await call("asc_prepare_write", {
    operation_id: "PATCH /v1/appStoreVersionLocalizations/{id}",
    ids: ["00000000-0000-0000-0000-000000000000"],
    body: JSON.stringify({ data: { type: "appStoreVersionLocalizations", id: "00000000-0000-0000-0000-000000000000", attributes: { whatsNew: "Test" } } }),
  });
  expect(prepared.isError).toBe(false);
  expect(prepared.value.confirmation_token).toMatch(/^[0-9a-f-]{36}$/);
  expect(kv.size).toBe(1);
}, 60000);
