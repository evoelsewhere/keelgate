/**
 * /api/skills/drafts: starts a preview from a repository address.
 *
 * POST { address, catalog?, integration? }  201 { data: SkillDraft }
 *      4xx, 502 { code, message }  skills-service's refusal, passed through
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import { createSkillDraft } from '@keelgate/server/skills-client';
import type { CreateSkillDraftRequest } from '@keelgate/shared/api';

export const POST = withAuth(async (req, session) => {
  const body = await readJsonObject<CreateSkillDraftRequest>(req);
  const draft = await createSkillDraft(session.accessToken, body);
  return NextResponse.json({ data: draft }, { status: 201 });
});
