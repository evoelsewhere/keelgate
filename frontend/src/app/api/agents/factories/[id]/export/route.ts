/** /api/agents/factories/{id}/export: the files of a factory, and the pull request that puts them into a repository. */
import 'server-only';

import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import { cancelExport, getFiles, openExport } from '@keelgate/server/factories-client';
import type { FactoryExportRequest } from '@keelgate/shared/api';

export const GET = withAuth<{ id: string }>(async (_req, session, context) => {
  const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
  try {
    return NextResponse.json(await getFiles(session.accessToken, id));
  } catch (err) {
    return refusal(err);
  }
});

export const POST = withAuth<{ id: string }>(async (req, session, context) => {
  const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
  const body = await readJsonObject<FactoryExportRequest>(req);
  try {
    return NextResponse.json(await openExport(session.accessToken, id, body), { status: 201 });
  } catch (err) {
    return refusal(err);
  }
});

export const DELETE = withAuth<{ id: string }>(async (_req, session, context) => {
  const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
  try {
    await cancelExport(session.accessToken, id);
    return new NextResponse(null, { status: 204 });
  } catch (err) {
    return refusal(err);
  }
});
