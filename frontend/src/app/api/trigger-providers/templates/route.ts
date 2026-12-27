import 'server-only';
import { type NextRequest, NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { sourceTemplates } from '@keelgate/server/triggers-client';

// GET /api/trigger-providers/templates: how to connect the tools that have a template.
export const GET = withAuth(async (_req: NextRequest, session) =>
  NextResponse.json({ data: await sourceTemplates(session.accessToken) }),
);
