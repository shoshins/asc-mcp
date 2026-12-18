import { describe as group, expect, it } from "vitest";
import {
  canonicalBody,
  checkQuery,
  describe,
  findOperation,
  InputError,
  resolvePath,
  search,
} from "../src/tools/catalog";
import { formatResponse, stripUploadOperations } from "../src/tools/tools";

group("catalog", () => {
  it("indexes the full API, including Xcode Cloud", () => {
    expect(search("", 0).total).toBe(1342);
    expect(findOperation("POST /v1/ciBuildRuns").b).toBe("CiBuildRunCreateRequest");
    expect(search("ciBuildRuns").operations.length).toBeGreaterThan(0);
  });

  it("describes request bodies and query parameters", () => {
    const d = describe("PATCH /v1/appStoreVersionLocalizations/{id}");
    expect(d.path_parameters).toEqual(["id"]);
    expect(JSON.stringify(d.request_body)).toContain("whatsNew");
    expect(describe("GET /v1/apps").query_parameters.some((q) => q.name === "fields[apps]")).toBe(true);
  });

  it("rejects unknown operations", () => {
    expect(() => findOperation("GET /v1/nope")).toThrow(InputError);
  });
});

group("path ids", () => {
  const op = findOperation("GET /v1/apps/{id}");
  it("substitutes ids", () => expect(resolvePath(op, ["123456"])).toBe("/v1/apps/123456"));
  it("requires the exact id count", () => {
    expect(() => resolvePath(op, [])).toThrow(InputError);
    expect(() => resolvePath(op, ["1", "2"])).toThrow(InputError);
  });
  it.each(["../users", "a/b", "a?b=1", "a#b", "", "a b", "%2e%2e"])("rejects %j", (id) => {
    expect(() => resolvePath(op, [id])).toThrow(InputError);
  });
});

group("query", () => {
  const op = findOperation("GET /v1/apps");
  it("accepts documented parameters", () =>
    expect(checkQuery(op, { limit: "5", "fields[apps]": "name" })).toEqual({ limit: "5", "fields[apps]": "name" }));
  it("rejects undocumented parameters", () => expect(() => checkQuery(op, { evil: "1" })).toThrow(InputError));
});

group("write bodies", () => {
  const patch = findOperation("PATCH /v1/appStoreVersionLocalizations/{id}");
  it("returns canonical JSON, collapsing duplicate keys to what is sent", () => {
    expect(canonicalBody(patch, '{"data": {"a":1, "a":2}}')).toBe('{"data":{"a":2}}');
  });
  it("requires a body when the operation defines one", () => expect(() => canonicalBody(patch, undefined)).toThrow(InputError));
  it.each(["[]", "1", "null", "{bad"])("rejects %j", (b) => expect(() => canonicalBody(patch, b)).toThrow(InputError));
  it("rejects bodies on GET", () => expect(() => canonicalBody(findOperation("GET /v1/apps"), "{}")).toThrow(InputError));
});

group("responses", () => {
  it("strips presigned uploadOperations at any depth", () => {
    const input = { data: { attributes: { uploadOperations: [{ url: "https://x" }], name: "a" } }, included: [{ uploadOperations: [] }] };
    expect(JSON.stringify(stripUploadOperations(input))).not.toContain("uploadOperations");
  });

  it("decodes gzip reports as TSV", async () => {
    const tsv = "Provider\tUnits\nAPPLE\t3\n";
    const gz = new Uint8Array(
      await new Response(new Blob([tsv]).stream().pipeThrough(new CompressionStream("gzip"))).arrayBuffer(),
    );
    const res = await formatResponse({ status: 200, contentType: "application/a-gzip", body: gz });
    expect(res.result).toEqual({ format: "tsv", content: tsv });
  });

  it("rejects oversized output instead of truncating", async () => {
    const big = new TextEncoder().encode(JSON.stringify({ data: "x".repeat(500 * 1024) }));
    await expect(formatResponse({ status: 200, contentType: "application/json", body: big })).rejects.toThrow(InputError);
  });
});
