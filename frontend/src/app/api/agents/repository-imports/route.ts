/**
 * /api/agents/repository-imports
 *
 * GET                            200 { imports }
 * POST RepositoryImportRequest   201 RepositoryImport
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { createImport, listImports } from '@keelgate/server/repository-imports-client';
import type { RepositoryImportRequest } from '@keelgate/shared/api';

export const GET = withAuth(async (_req, session) => {
  try {
    return NextResponse.json(await listImports(session.accessToken));
  } catch (err) {
    return refusal(err);
  }
});

export const POST = withAuth(async (req, session) => {
  const body = await readJsonObject<RepositoryImportRequest>(req);
  try {
    return NextResponse.json(await createImport(session.accessToken, body), { status: 201 });
  } catch (err) {
    return refusal(err);
  }
});
