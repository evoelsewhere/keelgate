/**
 * Cloudflare Access as an OIDC provider.
 *
 * Its token endpoint sends no CORS headers, so the browser cannot read the reply
 * to the PKCE code exchange. For these issuers only, the exchange goes through
 * `POST /api/auth/oidc-token`, which makes the same call from the server.
 */
const ACCESS_ISSUER =
  /^https:\/\/[a-z0-9-]+\.cloudflareaccess\.com\/cdn-cgi\/access\/sso\/oidc\/([0-9a-f]{64})$/;

/** Returns the client ID in a Cloudflare Access issuer URL, or null for any other issuer. */
export function accessIssuerClientId(issuerUrl: string): string | null {
  return ACCESS_ISSUER.exec(issuerUrl)?.[1] ?? null;
}
