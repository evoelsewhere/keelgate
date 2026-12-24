/** POST /api/agents/repository-import-preview: what an import would do. It changes nothing. */
import 'server-only';

import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { previewImport } from '@keelgate/server/repository-imports-client';
import type { RepositoryImportRequest } from '@keelgate/shared/api';

export const POST = withAuth(async (req, session) => {
  const body = await readJsonObject<RepositoryImportRequest>(req);
  try {
    return NextResponse.json(await previewImport(session.accessToken, body));
  } catch (err) {
    return refusal(err);
  }
});
