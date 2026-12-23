/**
 * /api/skills/bundles/[slug]: BFF proxy for one skill bundle. Both need skills:bundles:write, and a
 * bundle declared in git answers 409.
 *
 * PATCH   200 { data: SkillBundle }  body: UpdateBundleRequest
 * DELETE  204
 */
import 'server-only';

import { type NextRequest, NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { deleteBundle, updateBundle } from '@keelgate/server/skills-client';
import { invalidBody, readBundleBody } from '../bundle-body';
import { bundleRefs, pluginRefs } from '../../../../(dashboard)/catalogs/_types';

type Params = { slug: string };

export const PATCH = withAuth(
  async (req: NextRequest, session, context?: { params: Promise<Params> }) => {
    const { slug } = await (context?.params ?? Promise.resolve({ slug: '' }));
    const body = await readBundleBody(req);
    if (!body || (body.skills && (body.add_skills || body.remove_skills))) return invalidBody();
    if (body.plugins && (body.add_plugins || body.remove_plugins)) return invalidBody();
    const updated = await updateBundle(session.accessToken, slug, {
      name: body.name,
      description: body.description,
      skills: body.skills && bundleRefs(body.skills),
      add_skills: body.add_skills && bundleRefs(body.add_skills),
      remove_skills: body.remove_skills && bundleRefs(body.remove_skills),
      plugins: body.plugins && pluginRefs(body.plugins),
      add_plugins: body.add_plugins && pluginRefs(body.add_plugins),
      remove_plugins: body.remove_plugins && pluginRefs(body.remove_plugins),
    });
    return NextResponse.json({ data: updated });
  },
);

export const DELETE = withAuth(
  async (_req: NextRequest, session, context?: { params: Promise<Params> }) => {
    const { slug } = await (context?.params ?? Promise.resolve({ slug: '' }));
    await deleteBundle(session.accessToken, slug);
    return new NextResponse(null, { status: 204 });
  },
);
