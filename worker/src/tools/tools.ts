// App Store Connect MCP tools: discovery, reads, and confirmed writes.
import type { McpServer } from "@modelcontextprotocol/server";
import { z } from "zod";
import { canonicalBody, checkQuery, describe, findOperation, InputError, operationId, resolvePath, search } from "./catalog";
import { type AscCredentials, ascRequest, type AscResponse, NotConfiguredError } from "./client";

const MAX_OUTPUT = 400 * 1024;
const WRITE_TTL_SECONDS = 300;

type ToolResult = { content: { type: "text"; text: string }[]; isError?: boolean };
const ok = (value: unknown): ToolResult => ({ content: [{ type: "text", text: JSON.stringify(value) }] });
const fail = (text: string): ToolResult => ({ isError: true, content: [{ type: "text", text }] });

/** Removes presigned upload URLs and headers, which act as write capabilities. */
export function stripUploadOperations(value: unknown): unknown {
  if (Array.isArray(value)) return value.map(stripUploadOperations);
  if (value && typeof value === "object") {
    const out: Record<string, unknown> = {};
    for (const [k, v] of Object.entries(value)) if (k !== "uploadOperations") out[k] = stripUploadOperations(v);
    return out;
  }
  return value;
}

async function gunzip(bytes: Uint8Array): Promise<Uint8Array> {
  const stream = new Blob([bytes.slice()]).stream().pipeThrough(new DecompressionStream("gzip"));
  return new Uint8Array(await new Response(stream).arrayBuffer());
}

/** Normalizes an Apple response into a bounded tool result. */
export async function formatResponse(res: AscResponse): Promise<{ status: number; ok: boolean; result: unknown }> {
  let bytes = res.body;
  const gzipped = res.contentType.includes("gzip") || (bytes[0] === 0x1f && bytes[1] === 0x8b);
  if (gzipped) bytes = await gunzip(bytes);
  if (bytes.byteLength > MAX_OUTPUT)
    throw new InputError(
      "Response is larger than 400 KB. Narrow it with limit, fields[...] or filter[...] query parameters, or page with the cursor.",
    );
  const text = new TextDecoder().decode(bytes);
  let result: unknown = text;
  if (!gzipped && res.contentType.includes("json") && text) {
    try {
      result = stripUploadOperations(JSON.parse(text));
    } catch {
      /* keep text */
    }
  } else if (gzipped) {
    result = { format: "tsv", content: text };
  }
  return { status: res.status, ok: res.status >= 200 && res.status < 300, result: result === "" ? null : result };
}

function errorResult(error: unknown): ToolResult {
  if (error instanceof InputError || error instanceof NotConfiguredError) return fail(error.message);
  console.warn(JSON.stringify({ event: "asc_failed", kind: (error as Error)?.name ?? "Unknown" }));
  return fail("App Store Connect request failed before a response was received.");
}

interface PendingWrite {
  method: string;
  operation_id: string;
  path: string;
  query?: Record<string, string>;
  body?: string;
  owner: string;
}

const idsSchema = z.array(z.string().max(256)).max(8).optional().describe("Path placeholder values, left to right");
const querySchema = z
  .record(z.string(), z.string())
  .optional()
  .describe('Documented query parameters with raw values, e.g. {"limit":"20","fields[apps]":"name,bundleId"}');

/** The subset of a Workers KV namespace used to hold pending writes. */
export interface PendingWriteStore {
  get(key: string, type: "json"): Promise<unknown>;
  put(key: string, value: string, options: { expirationTtl: number }): Promise<void>;
  delete(key: string): Promise<void>;
}

export interface AscToolsOptions {
  /** App Store Connect team API key, usually from Worker secrets. */
  credentials: AscCredentials;
  /** Stores prepared writes for 5 minutes, e.g. a KV namespace. */
  store: PendingWriteStore;
  /**
   * Returns the signed-in user allowed to use these tools for the current request,
   * or undefined to refuse. Prepared writes are bound to this value.
   */
  owner: () => string | undefined;
}

/** Registers the App Store Connect tools on an MCP server. */
export function registerAscTools(server: McpServer, { credentials, store, owner }: AscToolsOptions): void {
  const guard =
    <A>(fn: (args: A, user: string) => Promise<ToolResult>) =>
    async (args: A): Promise<ToolResult> => {
      const user = owner();
      if (!user) return fail("Not authorized.");
      try {
        return await fn(args, user);
      } catch (error) {
        return errorResult(error);
      }
    };

  server.registerTool(
    "asc_search_operations",
    {
      description:
        "Search the App Store Connect API catalog (apps, versions, builds, TestFlight, pricing, in-app purchases, subscriptions, reviews, reports, Xcode Cloud ciProducts/ciWorkflows/ciBuildRuns). Matches method, path or resource name; returns exact operation IDs, 50 per page.",
      annotations: { readOnlyHint: true, openWorldHint: false },
      inputSchema: z
        .object({
          query: z.string().max(200).default("").describe('Substring, e.g. "appStoreVersions" or "POST /v1/ciBuildRuns"'),
          offset: z.number().int().min(0).default(0),
        })
        .strict(),
    },
    guard(async ({ query, offset }: { query: string; offset: number }) => ok(search(query, offset))),
  );

  server.registerTool(
    "asc_describe_operation",
    {
      description:
        "Show an App Store Connect operation's path ids, query parameters (with allowed values) and request body shape. Call before asc_read or asc_prepare_write.",
      annotations: { readOnlyHint: true, openWorldHint: false },
      inputSchema: z.object({ operation_id: z.string().max(300).describe('e.g. "GET /v1/apps/{id}"') }).strict(),
    },
    guard(async ({ operation_id }: { operation_id: string }) => ok(describe(operation_id))),
  );

  server.registerTool(
    "asc_read",
    {
      description:
        "Run a GET operation against App Store Connect and return one page of JSON (or TSV for sales/finance reports). Follow links.next by passing its cursor query parameter.",
      annotations: { readOnlyHint: true, openWorldHint: true, idempotentHint: true },
      inputSchema: z
        .object({ operation_id: z.string().max(300), ids: idsSchema, query: querySchema })
        .strict(),
    },
    guard(async ({ operation_id, ids, query }: { operation_id: string; ids?: string[]; query?: Record<string, string> }) => {
      const op = findOperation(operation_id);
      if (op.m !== "GET") throw new InputError("asc_read only runs GET operations. Use asc_prepare_write for changes.");
      const path = resolvePath(op, ids);
      const res = await formatResponse(await ascRequest(credentials, "GET", path, checkQuery(op, query), undefined));
      return res.ok ? ok(res.result) : { ...ok({ status: res.status, error: res.result }), isError: true };
    }),
  );

  server.registerTool(
    "asc_prepare_write",
    {
      description:
        "Prepare a POST, PATCH or DELETE (e.g. edit metadata, submit for review, start an Xcode Cloud build). Does NOT contact Apple. Returns the exact request and a single-use token valid for 5 minutes. Show the full preview to the user and get explicit approval before calling asc_execute_write.",
      annotations: { readOnlyHint: true, openWorldHint: false },
      inputSchema: z
        .object({
          operation_id: z.string().max(300),
          ids: idsSchema,
          query: querySchema,
          body: z.string().max(256 * 1024).optional().describe("JSON object request body as a string"),
        })
        .strict(),
    },
    guard(
      async (
        { operation_id, ids, query, body }: { operation_id: string; ids?: string[]; query?: Record<string, string>; body?: string },
        user,
      ) => {
        const op = findOperation(operation_id);
        if (op.m === "GET") throw new InputError("Use asc_read for GET operations.");
        const pending: PendingWrite = {
          method: op.m,
          operation_id: operationId(op),
          path: resolvePath(op, ids),
          query: Object.keys(query ?? {}).length ? checkQuery(op, query) : undefined,
          body: canonicalBody(op, body),
          owner: user,
        };
        const token = crypto.randomUUID();
        await store.put("asc_write:" + token, JSON.stringify(pending), { expirationTtl: WRITE_TTL_SECONDS });
        const { owner: _, ...preview } = pending;
        return ok({
          preview: { ...preview, body: pending.body ? JSON.parse(pending.body) : undefined },
          confirmation_token: token,
          expires_in_seconds: WRITE_TTL_SECONDS,
          note: "Nothing has been sent to Apple. Ask the user to approve this exact request before asc_execute_write.",
        });
      },
    ),
  );

  server.registerTool(
    "asc_execute_write",
    {
      description:
        "Execute a write prepared by asc_prepare_write, only after the user explicitly approved its exact preview. The token is consumed even if the request fails. Never retry automatically; if the outcome is unknown, check the current state with asc_read first.",
      annotations: { readOnlyHint: false, destructiveHint: true, idempotentHint: false, openWorldHint: true },
      inputSchema: z.object({ confirmation_token: z.string().uuid() }).strict(),
    },
    guard(async ({ confirmation_token }: { confirmation_token: string }, user) => {
      const key = "asc_write:" + confirmation_token;
      const pending = (await store.get(key, "json")) as PendingWrite | null;
      if (!pending || pending.owner !== user)
        return fail("Confirmation token is invalid, expired or already used. Prepare the write again.");
      await store.delete(key);
      let res: AscResponse;
      try {
        res = await ascRequest(credentials, pending.method, pending.path, pending.query, pending.body);
      } catch (error) {
        if (error instanceof NotConfiguredError) return fail(error.message);
        return {
          isError: true,
          ...ok({
            outcome: "unknown",
            operation_id: pending.operation_id,
            path: pending.path,
            note: "No response was received; Apple may or may not have applied the change. Check with asc_read before preparing anything else.",
          }),
        };
      }
      const formatted = await formatResponse(res).catch(() => ({ status: res.status, ok: res.status < 300, result: null }));
      return {
        ...(formatted.ok ? {} : { isError: true }),
        ...ok({
          outcome: formatted.ok ? "succeeded" : "rejected",
          status: formatted.status,
          operation_id: pending.operation_id,
          path: pending.path,
          result: formatted.result,
        }),
      };
    }),
  );
}
