/**
 * /api/skills/uploads/skills/[name]: removes one uploaded skill.
 *
 * DELETE 204
 *        4xx { code, message }  skills-service's refusal, such as `in_use`
 */
import 'server-only';

import { NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { deleteUploadedSkill } from '@keelgate/server/skills-client';

export const DELETE = withAuth<{ name: string }>(async (_req, session, context) => {
  const { name } = await (context?.params ?? Promise.resolve({ name: '' }));
  await deleteUploadedSkill(session.accessToken, name);
  return new NextResponse(null, { status: 204 });
});
