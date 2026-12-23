/**
 * /api/skills/drafts/[id]/accept: imports the choice of a preview, or accepts its update.
 *
 * POST AcceptSkillDraftRequest  200 { data: AcceptSkillDraftResponse }
 *      4xx { code, message }  skills-service's refusal, passed through
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { acceptSkillDraft } from '@keelgate/server/skills-client';
import type { AcceptSkillDraftRequest } from '@keelgate/shared/api';

export const POST = withAuth<{ id: string }>(async (req, session, context) => {
  const { id } = await (context?.params ?? Promise.resolve({ id: '' }));
  const body = await readJsonObject<AcceptSkillDraftRequest>(req);
  return NextResponse.json({ data: await acceptSkillDraft(session.accessToken, id, body) });
});
