/**
 * /api/skills/sources/[slug]: BFF proxy for one skill source.
 *
 * GET    200 { data: SkillSourceDetail }
 * PUT    { version, name?, origin?, ref?, follow? }  200 { data: SkillSourceDetail }
 * DELETE 204
 *     4xx { code, message }  skills-service's refusal, such as `conflict` or `in_use`
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { readJsonObject, withAuth } from '@keelgate/server/route-helpers';
import {
  deleteSkillSource,
  fetchSkillSource,
  updateSkillSource,
} from '@keelgate/server/skills-client';
import type { UpdateSkillSourceRequest } from '@keelgate/shared/api';

type Params = { slug: string };

export const GET = withAuth<Params>(async (_req, session, context) => {
  const { slug } = await (context?.params ?? Promise.resolve({ slug: '' }));
  return NextResponse.json({ data: await fetchSkillSource(session.accessToken, slug) });
});

export const PUT = withAuth<Params>(async (req, session, context) => {
  const { slug } = await (context?.params ?? Promise.resolve({ slug: '' }));
  const body = await readJsonObject<UpdateSkillSourceRequest>(req);
  return NextResponse.json({ data: await updateSkillSource(session.accessToken, slug, body) });
});

export const DELETE = withAuth<Params>(async (_req, session, context) => {
  const { slug } = await (context?.params ?? Promise.resolve({ slug: '' }));
  await deleteSkillSource(session.accessToken, slug);
  return new NextResponse(null, { status: 204 });
});
