/**
 * /api/agents/environment-suggestions
 *
 * POST SuggestionRequest   200 EnvironmentSuggestion
 * GET  ?connection=name    200 { repositories } the caller may read through the connection
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { refusal } from '@keelgate/server/agents-write';
import {
  listSuggestionRepositories,
  suggestEnvironment,
} from '@keelgate/server/sandbox-services-client';
import type { SuggestionRequest } from '@keelgate/shared/api';

export const GET = withAuth(async (req, session) => {
  const connection = new URL(req.url).searchParams.get('connection') ?? '';
  try {
    return NextResponse.json(await listSuggestionRepositories(session.accessToken, connection));
  } catch (err) {
    return refusal(err);
  }
});

export const POST = withAuth(async (req, session) => {
  const body = await readJsonObject<SuggestionRequest>(req);
  try {
    return NextResponse.json(await suggestEnvironment(session.accessToken, body));
  } catch (err) {
    return refusal(err);
  }
});
