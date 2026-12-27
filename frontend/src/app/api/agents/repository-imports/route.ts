/**
 * POST /api/agents/repository-imports with a RepositoryImportRequest: 201 RepositoryImport
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { createImport } from '@keelgate/server/repository-imports-client';
import type { RepositoryImportRequest } from '@keelgate/shared/api';

export const POST = withAuth(async (req, session) => {
  const body = await readJsonObject<RepositoryImportRequest>(req);
  try {
    return NextResponse.json(await createImport(session.accessToken, body), { status: 201 });
  } catch (err) {
    return refusal(err);
  }
});
