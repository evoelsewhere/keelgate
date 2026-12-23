/**
 * /api/skills/marketplaces/[slug]: BFF proxy for one console Marketplace. Both need
 * skills:marketplaces:write, and a Marketplace declared in git answers 409.
 *
 * PATCH   200 { data: Marketplace }  body: UpdateMarketplaceRequest
 * DELETE  204
 *         409 { code: 'marketplace_in_use', message, details: { bundles } }  without ?confirm=true
 */
import 'server-only';

import { type NextRequest, NextResponse } from 'next/server';
import { ApiError } from '@keelgate/server/api-error';
import { withAuth } from '@keelgate/server/route-helpers';
import { deleteMarketplace, updateMarketplace } from '@keelgate/server/skills-client';
import { invalidMarketplaceBody, readMarketplaceBody } from '../marketplace-body';

type Params = { slug: string };

export const PATCH = withAuth(
  async (req: NextRequest, session, context?: { params: Promise<Params> }) => {
    const { slug } = await (context?.params ?? Promise.resolve({ slug: '' }));
    const body = await readMarketplaceBody(req);
    if (!body || body.slug !== undefined) return invalidMarketplaceBody();
    const updated = await updateMarketplace(session.accessToken, slug, body);
    return NextResponse.json({ data: updated });
  },
);

export const DELETE = withAuth(
  async (req: NextRequest, session, context?: { params: Promise<Params> }) => {
    const { slug } = await (context?.params ?? Promise.resolve({ slug: '' }));
    const confirm = req.nextUrl.searchParams.get('confirm') === 'true';
    try {
      await deleteMarketplace(session.accessToken, slug, confirm);
    } catch (err) {
      // withAuth keeps other details from the browser. The bundle names are what the user confirms.
      if (err instanceof ApiError && err.code === 'marketplace_in_use') {
        return NextResponse.json(
          { code: err.code, message: err.message, details: { bundles: err.details?.bundles } },
          { status: err.status },
        );
      }
      throw err;
    }
    return new NextResponse(null, { status: 204 });
  },
);
