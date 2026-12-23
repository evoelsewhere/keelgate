/**
 * /api/skills/bundles: BFF proxy for the tenant's skill bundles.
 *
 * GET   200 { data: BundleRow[] }  each bundle with the number of agents it is assigned to
 * POST  201 { data: SkillBundle }  body: CreateBundleRequest; needs skills:bundles:write
 *       4xx { code, message }       skills-service's refusal, passed through
 */
import 'server-only';

import { type NextRequest, NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { createBundle } from '@keelgate/server/skills-client';
import { invalidBody, readBundleBody } from './bundle-body';
import { loadBundles } from '../../../(dashboard)/catalogs/_services/skills-server';
import { bundleRefs, pluginRefs } from '../../../(dashboard)/catalogs/_types';

export const GET = withAuth(async (_req: NextRequest, session) => {
  const result = await loadBundles(session.accessToken);
  if (!result.ok) {
    return NextResponse.json(
      { code: 'upstream_error', message: result.message },
      { status: result.status },
    );
  }
  return NextResponse.json({ data: result.data });
});

export const POST = withAuth(async (req: NextRequest, session) => {
  const body = await readBundleBody(req);
  if (!body?.slug || !body.name || !(body.skills || body.plugins)) return invalidBody();
  if (body.add_skills || body.remove_skills || body.add_plugins || body.remove_plugins)
    return invalidBody();
  const created = await createBundle(session.accessToken, {
    slug: body.slug,
    name: body.name,
    description: body.description ?? '',
    skills: bundleRefs(body.skills ?? []),
    plugins: body.plugins && pluginRefs(body.plugins),
  });
  return NextResponse.json({ data: created }, { status: 201 });
});
