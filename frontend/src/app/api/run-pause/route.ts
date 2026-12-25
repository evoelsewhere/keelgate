/**
 * /api/run-pause: the pause of new runs, for the whole install.
 *
 * GET ?at_work=1               200 { data: RunPause }  with the runs at work, where the person may see them
 * PUT { reason, minutes }      200 { data: RunPause }
 * DELETE                       200 { data: RunPause }
 *     4xx { code, message }  the upstream refusal
 */
import 'server-only';

import { type NextRequest, NextResponse } from 'next/server';
import { ApiError, keelgateClient } from '@keelgate/server/client';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import type { RunPause } from '@keelgate/shared/api';

const STATUS = '/identity/run-pause';
const SETTING = '/identity/platform-settings/run-pause';

const auth = (accessToken: string) => ({ Authorization: `Bearer ${accessToken}` });

function answer(pause: RunPause | undefined): NextResponse {
  if (!pause) throw new ApiError(502, 'UPSTREAM_ERROR', 'empty answer about the pause');
  return NextResponse.json({ data: pause });
}

export const GET = withAuth(async (req: NextRequest, session) => {
  const headers = auth(session.accessToken);
  const pause = await keelgateClient.get<RunPause>(STATUS, headers);
  if (req.nextUrl.searchParams.get('at_work') !== '1') return answer(pause);
  try {
    return answer(await keelgateClient.get<RunPause>(SETTING, headers));
  } catch (err) {
    // Another organization manages the platform. Everybody still sees the pause.
    if (err instanceof ApiError && err.status === 403) return answer(pause);
    throw err;
  }
});

export const PUT = withAuth(async (req: NextRequest, session) => {
  const { reason, minutes } = await readJsonObject<Record<string, unknown>>(req);
  return answer(
    await keelgateClient.put<RunPause>(SETTING, { reason, minutes }, auth(session.accessToken)),
  );
});

export const DELETE = withAuth(async (_req, session) =>
  answer(await keelgateClient.delete<RunPause>(SETTING, auth(session.accessToken))),
);
