// Operation catalog generated from Apple's App Store Connect OpenAPI
// specification (scripts/build-catalog.mjs), plus request validation.
import data from "./catalog.json";

interface QueryParam {
  n: string;
  r?: 1;
  e?: string[];
}
export interface Operation {
  m: "GET" | "POST" | "PATCH" | "DELETE";
  p: string;
  t: string;
  q?: QueryParam[];
  d?: 1;
  b?: string;
}

const catalog = data as { version: string; operations: Operation[]; bodies: Record<string, unknown> };
export const API_VERSION = catalog.version;
const byId = new Map(catalog.operations.map((op) => [op.m + " " + op.p, op]));
const PAGE = 50;

export class InputError extends Error {}

export const operationId = (op: Operation) => op.m + " " + op.p;
export const pathParameters = (op: Operation) => [...op.p.matchAll(/\{([^}]+)\}/g)].map((m) => m[1]);

export function findOperation(id: string): Operation {
  const op = byId.get(id.trim());
  if (!op) throw new InputError(`Unknown operation "${id}". Use asc_search_operations to find exact operation IDs.`);
  return op;
}

export function search(query = "", offset = 0) {
  const needle = query.trim().toLowerCase();
  const matches = catalog.operations.filter(
    (op) => !needle || operationId(op).toLowerCase().includes(needle) || op.t.toLowerCase().includes(needle),
  );
  const page = matches.slice(offset, offset + PAGE).map((op) => ({
    operation_id: operationId(op),
    resource: op.t,
    ...(op.d ? { deprecated: true } : {}),
  }));
  return {
    api_version: API_VERSION,
    total: matches.length,
    operations: page,
    ...(offset + PAGE < matches.length ? { next_offset: offset + PAGE } : {}),
  };
}

export function describe(id: string) {
  const op = findOperation(id);
  return {
    operation_id: operationId(op),
    resource: op.t,
    ...(op.d ? { deprecated: true } : {}),
    path_parameters: pathParameters(op),
    query_parameters: (op.q ?? []).map((q) => ({
      name: q.n,
      ...(q.r ? { required: true } : {}),
      ...(q.e ? { values: q.e } : {}),
    })),
    ...(op.b ? { request_body: { schema: op.b, shape: catalog.bodies[op.b] } } : {}),
  };
}

const ID_PATTERN = /^[A-Za-z0-9._~:+=@-]{1,256}$/;

/** Substitutes path placeholders in order, rejecting anything that could alter the path. */
export function resolvePath(op: Operation, ids: string[] = []): string {
  const names = pathParameters(op);
  if (ids.length !== names.length)
    throw new InputError(`${operationId(op)} needs ${names.length} id(s) (${names.join(", ") || "none"}); got ${ids.length}.`);
  let i = 0;
  return op.p.replace(/\{[^}]+\}/g, () => {
    const id = String(ids[i++]);
    if (!ID_PATTERN.test(id)) throw new InputError(`Invalid path id "${id.slice(0, 80)}".`);
    return encodeURIComponent(id);
  });
}

/** Accepts only documented query parameters with bounded string values. */
export function checkQuery(op: Operation, query: Record<string, string> = {}): Record<string, string> {
  const allowed = new Map((op.q ?? []).map((q) => [q.n, q]));
  const out: Record<string, string> = {};
  for (const [key, value] of Object.entries(query)) {
    if (!allowed.has(key))
      throw new InputError(`Unsupported query parameter "${key}" for ${operationId(op)}. Use asc_describe_operation.`);
    if (typeof value !== "string" || value.length > 4096) throw new InputError(`Invalid value for "${key}".`);
    out[key] = value;
  }
  for (const q of op.q ?? []) if (q.r && !(q.n in out)) throw new InputError(`Missing required query parameter "${q.n}".`);
  return out;
}

const MAX_BODY = 256 * 1024;

/**
 * Parses a JSON object body and returns its canonical serialization. The
 * canonical bytes are what the user approves and exactly what is sent.
 */
export function canonicalBody(op: Operation, body: string | undefined): string | undefined {
  if (op.m === "GET") {
    if (body) throw new InputError("GET operations take no body.");
    return undefined;
  }
  if (body === undefined || body === "") {
    if (op.b) throw new InputError(`${operationId(op)} requires a JSON body (${op.b}).`);
    return undefined;
  }
  if (body.length > MAX_BODY) throw new InputError("Request body is too large.");
  let parsed: unknown;
  try {
    parsed = JSON.parse(body);
  } catch {
    throw new InputError("Request body must be valid JSON.");
  }
  if (typeof parsed !== "object" || parsed === null || Array.isArray(parsed))
    throw new InputError("Request body must be a JSON object.");
  return JSON.stringify(parsed);
}
