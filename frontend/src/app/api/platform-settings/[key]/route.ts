/**
 * /api/platform-settings/{key}: saves one setting, or goes back to its default.
 *
 * PUT    { value, version }  200 { data: PlatformSetting }
 * DELETE                     200 { data: PlatformSetting }
 *     400 { code: 'invalid_theme', message, errors }  a theme that does not pass is not saved
 *     4xx { code, message }  the upstream refusal
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { ApiError } from '@keelgate/server/api-error';
import { publicOrigin } from '@keelgate/server/public-origin';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import {
  resetPlatformSetting,
  savePlatformSetting,
  themeFaults,
} from '../../../(dashboard)/settings/platform/_services/settings-server';

const KEYS = new Set([
  'product_name',
  'theme',
  'event_retention_days',
  'run_record_days',
  'environment_sizes',
  'disabled_software',
  'accepted_terms',
]);

async function settingKey(params: Promise<{ key: string }> | undefined): Promise<string> {
  const key = (await params)?.key ?? '';
  if (!KEYS.has(key)) throw new ApiError(404, 'not_found', 'there is no such setting');
  return key;
}

export const PUT = withAuth<{ key: string }>(async (req, session, context) => {
  const key = await settingKey(context?.params);
  const body = await readJsonObject<{ value?: unknown; version?: unknown }>(req);
  if (key === 'theme') {
    // Identity checks only the size. The rules of a theme exist once, here.
    const errors = await themeFaults(
      typeof body.value === 'string' ? body.value : '',
      publicOrigin(req),
    );
    if (errors.length > 0) {
      return NextResponse.json(
        { code: 'invalid_theme', message: 'the theme has errors', errors },
        { status: 400 },
      );
    }
  }
  return NextResponse.json({
    data: await savePlatformSetting(session.accessToken, key, {
      value: body.value,
      version: body.version,
    }),
  });
});

export const DELETE = withAuth<{ key: string }>(async (_req, session, context) => {
  const key = await settingKey(context?.params);
  return NextResponse.json({ data: await resetPlatformSetting(session.accessToken, key) });
});
