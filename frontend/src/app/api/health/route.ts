/**
 * BFF route: GET /api/health
 *
 * Liveness/readiness probe. Reports the keelgate version and theme hash (null when absent).
 * An invalid theme document makes it throw, so the container does not become healthy.
 */
import 'server-only';
import { NextResponse } from 'next/server';
import { getTheme } from '@keelgate/server/theme';

export async function GET() {
  const { keelgateVersion, theme } = await getTheme();
  return NextResponse.json({
    status: 'ok',
    version: keelgateVersion,
    theme: theme ? { hash: theme.hash } : null,
  });
}
