import type { NextConfig } from 'next';

const nextConfig: NextConfig = {
  // Treat the @keelgate/hades workspace package as local source so that
  // Next.js/Turbopack resolves its symlink for both JS and CSS imports.
  transpilePackages: ['@keelgate/hades'],
  // The skill pages moved under /catalogs. The query goes along, and the first match wins, so the
  // catch-all for a skill comes last.
  redirects: async () =>
    [
      ['/skills', '/catalogs'],
      ['/skills/bundles/:bundle', '/catalogs/bundles/:bundle'],
      ['/skills/sources/:slug', '/catalogs/sources/:slug'],
      ['/skills/drafts/:id', '/catalogs/drafts/:id'],
      ['/skills/:marketplace/:path*', '/catalogs/skills/:marketplace/:path*'],
    ].map(([source, destination]) => ({ source, destination, permanent: false })),
  // Emit standalone output for containerised deployments
  output: process.env.NEXT_OUTPUT === 'standalone' ? 'standalone' : undefined,
  // KEELGATE_OIDC_ISSUER_URL and KEELGATE_OIDC_CLIENT_ID have been intentionally
  // removed. Tenant OIDC configuration is now resolved at runtime via the
  // Home Realm Discovery endpoint (docs/adr/2026-04-01-home-realm-discovery-and-email-based-tenant-routing.md) — there is no longer a single
  // build-time issuer or client ID to bake in.
};

export default nextConfig;
