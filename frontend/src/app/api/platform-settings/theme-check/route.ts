/**
 * /api/platform-settings/theme-check: checks a theme document without saving it.
 *
 * POST { theme }  200 { data: ThemeCheckResult }
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { ApiError } from '@keelgate/server/api-error';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { checkTheme } from '../../../(dashboard)/settings/platform/_services/settings-server';

export const POST = withAuth(async (req) => {
  const { theme } = await readJsonObject<{ theme?: unknown }>(req);
  if (typeof theme !== 'string') throw new ApiError(400, 'bad_request', 'theme must be text');
  return NextResponse.json({ data: await checkTheme(theme) });
});
