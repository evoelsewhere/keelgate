/**
 * /api/skills/marketplaces: BFF proxy that adds a skill Marketplace.
 *
 * POST  201 { data: Marketplace }  body: CreateMarketplaceRequest; needs skills:marketplaces:write
 *       4xx, 5xx { code, message }  skills-service's refusal, passed through
 */
import 'server-only';

import { type NextRequest, NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { createMarketplace } from '@keelgate/server/skills-client';
import { invalidMarketplaceBody, readMarketplaceBody } from './marketplace-body';

export const POST = withAuth(async (req: NextRequest, session) => {
  const body = await readMarketplaceBody(req);
  const { slug, origin, owner, repo, integration } = body ?? {};
  if (!slug || !origin || !owner || !repo || !integration) return invalidMarketplaceBody();
  const created = await createMarketplace(session.accessToken, {
    slug,
    origin,
    owner,
    repo,
    ref: body?.ref ?? '',
    integration,
  });
  return NextResponse.json({ data: created }, { status: 201 });
});
