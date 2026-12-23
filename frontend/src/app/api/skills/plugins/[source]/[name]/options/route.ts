/**
 * /api/skills/plugins/[source]/[name]/options: the values of a plugin's settings.
 *
 * PUT PluginOptionsRequest  200 { data: PluginDetail }
 *     400 { code: 'invalid_request', message, details?: { fields } }  a value was refused
 *     4xx { code, message }  skills-service's refusal, passed through
 */
import 'server-only';

import { type NextRequest, NextResponse } from 'next/server';
import { isJsonObject, readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { putPluginOptions } from '@keelgate/server/skills-client';
import type { PluginOptionsRequest } from '@keelgate/shared/api';

const isValue = (value: unknown) =>
  value === null ||
  ['string', 'number', 'boolean'].includes(typeof value) ||
  (Array.isArray(value) && value.every((v) => typeof v === 'string'));

export const PUT = withAuth<{ source: string; name: string }>(
  async (req: NextRequest, session, context) => {
    const { source, name } = await (context?.params ?? Promise.resolve({ source: '', name: '' }));
    const { values } = await readJsonObject<Record<string, unknown>>(req);
    if (!isJsonObject(values) || !Object.values(values).every(isValue)) {
      return NextResponse.json(
        { code: 'invalid_request', message: 'Invalid options request.' },
        { status: 400 },
      );
    }
    const body = { values } as PluginOptionsRequest;
    return NextResponse.json({
      data: await putPluginOptions(session.accessToken, source, name, body),
    });
  },
);
