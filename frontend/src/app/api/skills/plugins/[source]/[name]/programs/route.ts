/**
 * /api/skills/plugins/[source]/[name]/programs: accepts hooks and local servers, or takes them back.
 * Needs skills:write.
 *
 * PUT PluginProgramsRequest  200 { data: PluginDetail }
 *     400 { code: 'invalid_request' | 'bad_request', message }
 *     4xx { code, message }  skills-service's refusal, such as 409 `conflict` for a changed digest
 */
import 'server-only';

import { type NextRequest, NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { putPluginPrograms } from '@keelgate/server/skills-client';
import type { PluginProgramAccept } from '@keelgate/shared/api';

const isList = <T>(value: unknown, item: (v: unknown) => boolean): value is T[] | undefined =>
  value === undefined || (Array.isArray(value) && value.every(item));

const isAccept = (v: unknown) => {
  const accept = v as Partial<PluginProgramAccept> | null;
  return typeof accept?.id === 'string' && typeof accept.digest === 'string';
};

export const PUT = withAuth<{ source: string; name: string }>(
  async (req: NextRequest, session, context) => {
    const { source, name } = await (context?.params ?? Promise.resolve({ source: '', name: '' }));
    const { accept, revoke } = await readJsonObject<Record<string, unknown>>(req);
    if (
      !isList<PluginProgramAccept>(accept, isAccept) ||
      !isList<string>(revoke, (id) => typeof id === 'string') ||
      (!accept?.length && !revoke?.length)
    ) {
      return NextResponse.json(
        { code: 'invalid_request', message: 'Invalid programs request.' },
        { status: 400 },
      );
    }
    const data = await putPluginPrograms(session.accessToken, source, name, {
      accept: accept?.map(({ id, digest }) => ({ id, digest })),
      revoke,
    });
    return NextResponse.json({ data });
  },
);
