// App Store Connect MCP server on Cloudflare Workers: OAuth for MCP clients,
// GitHub sign-in limited to ALLOWED_GITHUB_USERS, and the App Store Connect tools.
import OAuthProvider from "@cloudflare/workers-oauth-provider";
import { McpServer } from "@modelcontextprotocol/server";
import { createMcpHandler, getMcpAuthContext } from "agents/mcp/server";
import { env as workerEnv } from "cloudflare:workers";
import { allowedUser, type Env, type GrantProps } from "./env";
import { authHandler } from "./github";
import { registerAscTools } from "./tools";

const env = workerEnv as unknown as Env;

function createServer(): McpServer {
  const server = new McpServer({ name: "asc-mcp", version: "0.1.0" });
  registerAscTools(server, {
    credentials: { keyId: env.ASC_KEY_ID, issuerId: env.ASC_ISSUER_ID, privateKey: env.ASC_PRIVATE_KEY },
    store: env.OAUTH_KV,
    owner: () => allowedUser(getMcpAuthContext()?.props as Partial<GrantProps> | undefined, env),
  });
  return server;
}

const mcpHandler = createMcpHandler(createServer);

// The MCP resource is this Worker's own /mcp URL. Requests only reach the
// Worker through its configured hostnames, so the origin is trustworthy; one
// provider is kept per hostname (workers.dev and any custom domain).
const providers = new Map<string, OAuthProvider>();
function provider(origin: string): OAuthProvider {
  let p = providers.get(origin);
  if (!p) {
    p = new OAuthProvider({
      apiRoute: "/mcp",
      apiHandler: { fetch: (request: Request, e: unknown, ctx: ExecutionContext) => mcpHandler(request, e, ctx) },
      authorizeEndpoint: "/authorize",
      tokenEndpoint: "/token",
      clientRegistrationEndpoint: "/register",
      defaultHandler: authHandler as unknown as ExportedHandler,
      scopesSupported: ["offline_access"],
      accessTokenTTL: 3600,
      resourceMetadata: { resource: origin + "/mcp" },
    });
    providers.set(origin, p);
  }
  return p;
}

export default {
  fetch(request: Request, e: Cloudflare.Env, ctx: ExecutionContext): Promise<Response> {
    return provider(new URL(request.url).origin).fetch(request, e, ctx);
  },
} satisfies ExportedHandler<Cloudflare.Env>;
