// Authorization pages: the MCP client (ChatGPT, Claude, ...) sends the user
// here; they approve the client on a consent page, sign in with GitHub, and
// only users on ALLOWED_GITHUB_USERS get a grant. The GitHub token is used once
// to read the user's identity, then revoked; it is never stored.
import {
  AuthorizationError,
  authorizationErrorRedirect,
  CimdFetchError,
  type ConsentDescription,
} from "@cloudflare/workers-oauth-provider";
import { allowedUser, type Env, type GrantProps } from "./env";

const escape = (value: string) => value.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`);
const BASE_HEADERS = { "Cache-Control": "no-store", "Referrer-Policy": "no-referrer" };

function page(title: string, body: string, status = 200, headers = new Headers()): Response {
  for (const [k, v] of Object.entries(BASE_HEADERS)) headers.set(k, v);
  headers.set("Content-Type", "text/html; charset=utf-8");
  headers.set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'");
  return new Response(
    `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>${escape(title)}</title>` +
      `<style>body{font:16px system-ui;max-width:32rem;margin:3rem auto;padding:0 1rem}button{font:inherit;padding:.4rem 1rem}</style>${body}`,
    { status, headers },
  );
}

const notice = (message: string, status: number, headers?: Headers) =>
  page("App Store Connect MCP", `<h1>App Store Connect MCP</h1><p>${escape(message)}</p>`, status, headers);

function consentPage(details: ConsentDescription, handle: string): string {
  const name = escape(details.clientName);
  const origin = details.clientDomain
    ? `Published by <strong>${escape(details.clientDomain)}</strong>.`
    : "This app registered itself; its name is not verified.";
  return `<h1>Allow ${name} to use App Store Connect?</h1>
<p>${origin} Access will be sent to <strong>${escape(details.redirectHost)}</strong>.</p>
${details.redirectIsLoopback ? "<p><strong>This sends access to an app on your computer.</strong> Continue only if you just started signing in from it.</p>" : ""}
<p>It will be able to read your App Store Connect data and, after you approve each request, change it. You will sign in with GitHub next.</p>
<form method="post">
<input type="hidden" name="handle" value="${escape(handle)}">
<button name="decision" value="approve">Continue with GitHub</button> <button name="decision" value="deny">Deny</button>
</form>`;
}

const redirect = (location: string, headers: Headers) => {
  headers.set("Location", location);
  for (const [k, v] of Object.entries(BASE_HEADERS)) headers.set(k, v);
  return new Response(null, { status: 302, headers });
};

const base64url = (bytes: ArrayBuffer | Uint8Array) =>
  btoa(String.fromCharCode(...new Uint8Array(bytes)))
    .replace(/\+/g, "-")
    .replace(/\//g, "_")
    .replace(/=+$/, "");

async function githubIdentity(env: Env, code: string, verifier: string, callback: string) {
  const tokenRes = await fetch("https://github.com/login/oauth/access_token", {
    method: "POST",
    redirect: "error",
    signal: AbortSignal.timeout(8000),
    headers: { Accept: "application/json", "Content-Type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams({
      client_id: env.GITHUB_CLIENT_ID,
      client_secret: env.GITHUB_CLIENT_SECRET,
      code,
      redirect_uri: callback,
      code_verifier: verifier,
    }).toString(),
  });
  const token = tokenRes.ok ? ((await tokenRes.json()) as { access_token?: string }).access_token : undefined;
  if (!token) return undefined;
  try {
    const userRes = await fetch("https://api.github.com/user", {
      redirect: "error",
      signal: AbortSignal.timeout(8000),
      headers: { Authorization: "Bearer " + token, Accept: "application/vnd.github+json", "User-Agent": "asc-mcp" },
    });
    if (!userRes.ok) return undefined;
    const user = (await userRes.json()) as { id?: number; login?: string };
    return typeof user.id === "number" && typeof user.login === "string"
      ? { githubId: String(user.id), login: user.login }
      : undefined;
  } finally {
    // Only the identity was needed; revoke the token (best effort).
    await fetch(`https://api.github.com/applications/${encodeURIComponent(env.GITHUB_CLIENT_ID)}/token`, {
      method: "DELETE",
      redirect: "error",
      signal: AbortSignal.timeout(5000),
      headers: {
        Authorization: "Basic " + btoa(env.GITHUB_CLIENT_ID + ":" + env.GITHUB_CLIENT_SECRET),
        Accept: "application/vnd.github+json",
        "User-Agent": "asc-mcp",
      },
      body: JSON.stringify({ access_token: token }),
    }).catch(() => undefined);
  }
}

export const authHandler = {
  async fetch(request: Request, env: Env): Promise<Response> {
    const url = new URL(request.url);
    const oauth = env.OAUTH_PROVIDER;
    if (!env.GITHUB_CLIENT_ID || !env.GITHUB_CLIENT_SECRET || !env.ALLOWED_GITHUB_USERS?.trim())
      return notice("This server is not configured yet. See the setup guide.", 503);
    const callback = url.origin + "/callback";

    try {
      if (url.pathname === "/authorize" && request.method === "GET") {
        const authRequest = await oauth.parseAuthRequest(request);
        const details = await oauth.describeConsent(authRequest);
        const consent = await oauth.beginConsent(authRequest);
        return page("Authorize " + details.clientName, consentPage(details, consent.handle), 200, consent.headers);
      }

      if (url.pathname === "/authorize" && request.method === "POST") {
        const form = await request.formData();
        const handle = String(form.get("handle") ?? "");
        if (form.get("decision") !== "approve") {
          const denied = await oauth.denyConsent(request, handle);
          return redirect(denied.redirectTo, denied.headers);
        }
        const approved = await oauth.approveConsent(request, handle);
        const verifier = base64url(crypto.getRandomValues(new Uint8Array(32)));
        const { state, headers } = await oauth.beginUpstream(approved.request, {
          data: { verifier },
          headers: approved.headers,
        });
        const github = new URL("https://github.com/login/oauth/authorize");
        github.search = new URLSearchParams({
          client_id: env.GITHUB_CLIENT_ID,
          redirect_uri: callback,
          state,
          allow_signup: "false",
          code_challenge: base64url(await crypto.subtle.digest("SHA-256", new TextEncoder().encode(verifier))),
          code_challenge_method: "S256",
        }).toString();
        return redirect(github.href, headers);
      }

      if (url.pathname === "/callback" && request.method === "GET") {
        const { request: original, data, headers } = await oauth.finishUpstream<{ verifier: string }>(request);
        const code = url.searchParams.get("code");
        if (url.searchParams.get("error") || !code)
          return redirect(authorizationErrorRedirect(original, "access_denied"), headers);
        const user = await githubIdentity(env, code, data.verifier, callback);
        if (!user) return notice("GitHub sign-in failed. Start again from your app.", 502, headers);
        if (!allowedUser(user, env))
          return notice(`The GitHub account ${user.login} is not allowed on this server.`, 403, headers);
        const { redirectTo } = await oauth.completeAuthorization({
          request: original,
          userId: "github:" + user.githubId,
          scope: original.scope,
          metadata: { label: "App Store Connect MCP", login: user.login },
          props: user satisfies GrantProps,
        });
        return redirect(redirectTo, headers);
      }

      return notice("Not found.", 404);
    } catch (error) {
      if (error instanceof AuthorizationError && error.redirectTo) return Response.redirect(error.redirectTo, 302);
      if (error instanceof AuthorizationError) return notice(error.description, 400);
      if (error instanceof CimdFetchError) return notice("This app could not be verified.", 400);
      throw error;
    }
  },
};
