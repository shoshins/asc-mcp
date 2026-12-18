import type { OAuthHelpers } from "@cloudflare/workers-oauth-provider";

export interface Env {
  OAUTH_KV: KVNamespace;
  OAUTH_PROVIDER: OAuthHelpers;
  /**
   * GitHub accounts allowed to sign in: comma-separated user IDs (preferred,
   * they never change) or logins.
   */
  ALLOWED_GITHUB_USERS: string;
  /** GitHub OAuth app (secrets). Its callback URL is https://<worker>/callback. */
  GITHUB_CLIENT_ID: string;
  GITHUB_CLIENT_SECRET: string;
  /** App Store Connect team API key (secrets). */
  ASC_KEY_ID?: string;
  ASC_ISSUER_ID?: string;
  /** Contents of the AuthKey_XXXXXXXXXX.p8 file (PEM). */
  ASC_PRIVATE_KEY?: string;
}

/** Props stored with each grant and exposed to tools. */
export interface GrantProps extends Record<string, unknown> {
  githubId: string;
  login: string;
}

/** Returns the GitHub user ID when the user is on the allowlist; checked on every request. */
export function allowedUser(props: Partial<GrantProps> | undefined, env: Env): string | undefined {
  if (!props?.githubId || !props.login) return undefined;
  const allowed = (env.ALLOWED_GITHUB_USERS ?? "")
    .split(",")
    .map((s) => s.trim().toLowerCase())
    .filter(Boolean);
  const match = allowed.includes(props.githubId) || allowed.includes(props.login.toLowerCase());
  return match ? props.githubId : undefined;
}
