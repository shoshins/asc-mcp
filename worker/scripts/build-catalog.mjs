// Builds src/tools/catalog.json, a compact operation index of Apple's App Store
// Connect OpenAPI specification, small enough to bundle into the Worker.
//
// Usage: node scripts/build-catalog.mjs [path/to/openapi.oas.json]
// Without a path, downloads Apple's published specification.
import { readFile, writeFile, mkdtemp } from "node:fs/promises";
import { execFileSync } from "node:child_process";
import { tmpdir } from "node:os";
import { join } from "node:path";

const SPEC_URL =
  "https://developer.apple.com/sample-code/app-store-connect/app-store-connect-openapi-specification.zip";
const METHODS = ["get", "post", "patch", "delete"];
const MAX_ENUM = 40;

async function loadSpec(path) {
  if (path) return JSON.parse(await readFile(path, "utf8"));
  const dir = await mkdtemp(join(tmpdir(), "asc-spec-"));
  const zip = join(dir, "spec.zip");
  const res = await fetch(SPEC_URL);
  if (!res.ok) throw new Error(`download failed: HTTP ${res.status}`);
  await writeFile(zip, Buffer.from(await res.arrayBuffer()));
  execFileSync("unzip", ["-q", "-o", zip, "openapi.oas.json", "-d", dir]);
  return JSON.parse(await readFile(join(dir, "openapi.oas.json"), "utf8"));
}

const spec = await loadSpec(process.argv[2]);
const schemas = spec.components.schemas;
const deref = (node) => {
  let n = node;
  for (let i = 0; n && n.$ref && i < 10; i++) n = schemas[n.$ref.split("/").pop()];
  return n;
};

// Compact type description of a schema node, depth-limited.
function shape(node, depth = 0) {
  const n = deref(node);
  if (!n) return "unknown";
  if (n.enum) return n.enum.length > MAX_ENUM ? `enum(${n.enum.length} values)` : n.enum.join("|");
  if (n.oneOf || n.anyOf) return (n.oneOf || n.anyOf).map((x) => shape(x, depth + 1)).join(" or ");
  if (n.type === "array") return [shape(n.items, depth + 1)];
  if (n.type === "object" || n.properties) {
    if (depth > 4) return "object";
    const out = {};
    const req = new Set(n.required || []);
    for (const [k, v] of Object.entries(n.properties || {})) out[req.has(k) ? k : k + "?"] = shape(v, depth + 1);
    return out;
  }
  return n.format ? `${n.type}(${n.format})` : n.type || "unknown";
}

const ops = [];
const bodies = {};
for (const [path, item] of Object.entries(spec.paths)) {
  for (const method of METHODS) {
    const op = item[method];
    if (!op) continue;
    const params = [...(item.parameters || []), ...(op.parameters || [])].map(deref);
    const query = params
      .filter((p) => p.in === "query")
      .map((p) => {
        const s = deref(p.schema) || {};
        const items = deref(s.items) || {};
        const values = s.enum || items.enum;
        const q = { n: p.name };
        if (p.required) q.r = 1;
        if (values) q.e = values.length > MAX_ENUM ? values.slice(0, MAX_ENUM).concat("…") : values;
        return q;
      });
    const entry = { m: method.toUpperCase(), p: path, t: (op.tags || [])[0] || "" };
    if (query.length) entry.q = query;
    if (op.deprecated) entry.d = 1;
    const ref = op.requestBody?.content?.["application/json"]?.schema?.$ref;
    if (ref) {
      const name = ref.split("/").pop();
      entry.b = name;
      bodies[name] ??= shape({ $ref: ref });
    }
    ops.push(entry);
  }
}
ops.sort((a, b) => (a.p + a.m).localeCompare(b.p + b.m));

const out = { version: spec.info.version, operations: ops, bodies };
await writeFile(new URL("../src/tools/catalog.json", import.meta.url), JSON.stringify(out));
console.log(`App Store Connect API ${spec.info.version}: ${ops.length} operations, ${Object.keys(bodies).length} request bodies`);
