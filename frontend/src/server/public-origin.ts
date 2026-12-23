import 'server-only';

import type { NextRequest } from 'next/server';

/**
 * The console's public origin: the configured public URL, else the request's
 * Host with the request's own scheme. In the container `request.url` holds the
 * bind address, and a forwarded-host header is the client's to forge.
 */
export function publicOrigin(request: NextRequest): string {
  const configured = process.env.KEELGATE_APP_URL;
  if (configured && URL.canParse(configured)) return new URL(configured).origin;
  const host = request.headers.get('host');
  return host ? `${request.nextUrl.protocol}//${host}` : request.nextUrl.origin;
}
