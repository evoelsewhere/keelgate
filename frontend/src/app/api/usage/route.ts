import 'server-only';
import { type NextRequest, NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { fetchUsageFromGateway } from '../../(dashboard)/model-gateway/_services/usage-server';
import { listPATsFromIdentity } from '../../(dashboard)/model-gateway/_services/tokens-server';

export const GET = withAuth(async (req: NextRequest, session) => {
  const key = req.nextUrl.searchParams.get('key') ?? undefined;
  const agentSlug = req.nextUrl.searchParams.get('agent') ?? undefined;
  const status = req.nextUrl.searchParams.get('status') ?? undefined;
  const cursor = req.nextUrl.searchParams.get('cursor') ?? undefined;

  const [usageResult, patsResult] = await Promise.all([
    fetchUsageFromGateway(session.accessToken, {
      scope: 'tenant',
      tokenId: key,
      agentSlug,
      status,
      cursor,
    }),
    listPATsFromIdentity(session.accessToken),
  ]);

  if (!usageResult.ok) {
    console.error(`[GET /api/usage] upstream error ${usageResult.status}: ${usageResult.message}`);
    const clientStatus = usageResult.status >= 500 ? 502 : usageResult.status;
    return NextResponse.json(
      { code: 'upstream_error', message: 'Failed to load usage logs from inference gateway' },
      { status: clientStatus },
    );
  }

  return NextResponse.json({
    records: usageResult.records,
    hasNextPage: usageResult.hasNextPage,
    nextCursor: usageResult.nextCursor,
    limit: usageResult.limit,
    scope: usageResult.scope,
    pats: patsResult.ok ? patsResult.tokens : [],
  });
});
