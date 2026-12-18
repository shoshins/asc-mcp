// Calls the App Store Connect API through appstore-connect-sdk, which signs
// short-lived ES256 tokens with the team API key.
import { createClient } from "appstore-connect-sdk/client";

/** App Store Connect team API key. */
export interface AscCredentials {
  keyId?: string;
  issuerId?: string;
  /** Contents of the AuthKey_XXXXXXXXXX.p8 file (PEM). */
  privateKey?: string;
}

type Client = ReturnType<typeof createClient>;
let cached: { fingerprint: string; client: Client } | undefined;

export class NotConfiguredError extends Error {}

function client({ keyId, issuerId, privateKey }: AscCredentials): Client {
  if (!keyId || !issuerId || !privateKey)
    throw new NotConfiguredError("App Store Connect is not configured on this server.");
  const fingerprint = keyId + ":" + issuerId + ":" + privateKey.length;
  if (cached?.fingerprint !== fingerprint)
    cached = {
      fingerprint,
      // Secrets set from a file may keep literal "\n" sequences; restore real newlines.
      client: createClient({ privateKeyId: keyId, issuerId, privateKey: privateKey.replace(/\\n/g, "\n") }),
    };
  return cached.client;
}

export interface AscResponse {
  status: number;
  contentType: string;
  body: Uint8Array;
}

const MAX_RAW = 8 * 1024 * 1024;

export async function ascRequest(
  credentials: AscCredentials,
  method: string,
  path: string,
  query: Record<string, string> | undefined,
  body: string | undefined,
): Promise<AscResponse> {
  const result = await client(credentials).request({
    method: method as "GET",
    url: path,
    query,
    ...(body !== undefined
      ? { body, bodySerializer: (b: unknown) => b as string, headers: { "Content-Type": "application/json" } }
      : {}),
    parseAs: "stream",
    // The generic client attaches the signed token only when security is declared.
    security: [{ type: "http", scheme: "bearer" }],
    signal: AbortSignal.timeout(25000),
  });
  const response = result.response as Response;
  // Success bodies arrive unread as a stream; error bodies are already parsed by the client.
  let bytes: Uint8Array;
  if (result.data instanceof ReadableStream) bytes = new Uint8Array(await new Response(result.data).arrayBuffer());
  else if (result.error !== undefined)
    bytes = new TextEncoder().encode(typeof result.error === "string" ? result.error : JSON.stringify(result.error));
  else bytes = new Uint8Array();
  if (bytes.byteLength > MAX_RAW) throw new Error("App Store Connect response is too large.");
  return { status: response.status, contentType: response.headers.get("content-type") ?? "", body: bytes };
}
