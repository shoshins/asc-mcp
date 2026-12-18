# App Store Connect MCP on Cloudflare

**Connect your AI agent to App Store Connect, free, on Cloudflare.**

A remote MCP server you deploy to your own Cloudflare account on the free plan. Works with ChatGPT, claude.ai and any MCP client that supports remote servers. Nothing to install or keep running.

- Covers the whole App Store Connect API (1,342 operations), including TestFlight, metadata, pricing, reports and Xcode Cloud builds, through five tools instead of hundreds.
- Every change is a two-step request: the agent prepares it, you see the exact request, and it runs once after you approve.
- Sign-in with GitHub, limited to the accounts you list.

Requirements: a Cloudflare account (the free plan is enough), a GitHub account, and an App Store Connect API key (needs an Apple Developer Program membership).

## Deploy

1. **Deploy the Worker.**
   ```sh
   git clone https://github.com/shoshins/asc-mcp && cd asc-mcp/worker
   npm ci
   npx wrangler deploy
   ```
   Note the URL it prints, e.g. `https://asc-mcp.<your-subdomain>.workers.dev`. The KV namespace is created automatically.

2. **Create a GitHub OAuth app** at [github.com/settings/developers](https://github.com/settings/developers) → *New OAuth App*:
   - Homepage URL: your Worker URL
   - Authorization callback URL: `<your Worker URL>/callback`

   Generate a client secret.

3. **Create an App Store Connect API key**: App Store Connect → *Users and Access → Integrations → App Store Connect API → Team Keys*. Start with the **Developer** role. Download the `.p8` file (only possible once).

4. **Add the secrets and your GitHub account:**
   ```sh
   npx wrangler secret put GITHUB_CLIENT_ID
   npx wrangler secret put GITHUB_CLIENT_SECRET
   npx wrangler secret put ASC_KEY_ID
   npx wrangler secret put ASC_ISSUER_ID
   npx wrangler secret put ASC_PRIVATE_KEY < /path/to/AuthKey_XXXXXXXXXX.p8
   ```
   Set `ALLOWED_GITHUB_USERS` in `wrangler.jsonc` to your GitHub user ID (`gh api user --jq .id`) or login, comma-separated for several people, then run `npx wrangler deploy` again.

## Connect a client

Use `<your Worker URL>/mcp` as the server URL.

- **ChatGPT, claude.ai, Claude Desktop:** add a custom connector (remote MCP server) with that URL and OAuth authentication.
- **Claude Code:** `claude mcp add --transport http asc <your Worker URL>/mcp`

You'll approve the app, sign in with GitHub, and then can ask, for example: *"List my apps in App Store Connect."*

## Tools

| Tool | Purpose |
| --- | --- |
| `asc_search_operations` / `asc_describe_operation` | Find an operation and see its parameters and request body |
| `asc_read` | Run a GET operation (JSON, or TSV for sales and finance reports) |
| `asc_prepare_write` → `asc_execute_write` | Preview a POST/PATCH/DELETE, then run it once after you approve it (single-use, 5-minute token) |

Responses never include presigned upload URLs. File uploads (screenshots, builds) aren't supported here; use the [local server](../README.md) for those.

## Use the tools in your own Worker

```sh
npm install @shoshins/asc-mcp
```

```ts
import { registerAscTools } from "@shoshins/asc-mcp";

registerAscTools(server, {
  credentials: { keyId: env.ASC_KEY_ID, issuerId: env.ASC_ISSUER_ID, privateKey: env.ASC_PRIVATE_KEY },
  store: env.OAUTH_KV,                        // holds prepared writes for 5 minutes
  owner: () => currentUserIdOrUndefined(),    // refuse when undefined; writes are bound to it
});
```

`@modelcontextprotocol/server` and `zod` are peer dependencies.

## Develop

```sh
npm ci
npm run check     # typecheck, tests, package build
npm run catalog   # refresh the operation catalog from Apple's OpenAPI spec
```

Read-only live test against your account (never sends a write): `ASC_LIVE_ENV=/path/to/.env npx vitest run test/live.test.ts`, where the file has `ASC_KEY_ID`, `ASC_ISSUER_ID` and `ASC_PRIVATE_KEY_PATH`.

## License

MIT. Not affiliated with or endorsed by Apple.
