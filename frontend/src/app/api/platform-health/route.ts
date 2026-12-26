import 'server-only';
import { NextResponse } from 'next/server';
import { keelgateClient } from '@keelgate/server/client';
import { withAuth } from '@keelgate/server/route-helpers';
import type { PlatformHealth } from '@keelgate/shared/api';

/** GET /api/platform-health: how the platform's own services and what they stand on answer. */
export const GET = withAuth(async (_req, session) =>
  NextResponse.json({
    data: await keelgateClient.get<PlatformHealth>('/identity/platform-settings/service-health', {
      Authorization: `Bearer ${session.accessToken}`,
    }),
  }),
);
