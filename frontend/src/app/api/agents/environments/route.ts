import 'server-only';
import { type NextRequest, NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { listEnvironments, createEnvironment } from '@keelgate/server/environments-client';
import { ApiError } from '@keelgate/server/client';
import type { EnvironmentRequest } from '@keelgate/shared/api';

// GET /api/agents/environments — the tenant's environments, read from
// keelgate-agents over the mesh; session forwarded by withAuth.
export const GET = withAuth(async (_req, session) => {
  try {
    const environments = await listEnvironments(session.accessToken);
    return NextResponse.json({ data: environments });
  } catch (err) {
    if (err instanceof ApiError) {
      return NextResponse.json({ code: err.code, message: err.message }, { status: err.status });
    }
    throw err;
  }
});

// POST /api/agents/environments — create an environment (201).
export const POST = withAuth(async (req: NextRequest, session) => {
  const body = await readJsonObject<EnvironmentRequest>(req);
  if (!body.name?.trim()) {
    return NextResponse.json(
      { code: 'validation_error', message: 'name is required' },
      { status: 400 },
    );
  }
  try {
    const created = await createEnvironment(session.accessToken, {
      slug: body.slug ?? '',
      name: body.name,
      description: body.description ?? '',
      sandbox_image: body.sandbox_image ?? '',
      size: body.size ?? { cpu: '', memory: '', disk: '' },
      egress_hosts: body.egress_hosts ?? [],
      connectors: body.connectors ?? [],
      software: body.software ?? [],
      variables: body.variables ?? [],
      setup_script: body.setup_script ?? '',
    });
    return NextResponse.json({ data: created }, { status: 201 });
  } catch (err) {
    if (err instanceof ApiError) {
      return NextResponse.json({ code: err.code, message: err.message }, { status: err.status });
    }
    throw err;
  }
});
