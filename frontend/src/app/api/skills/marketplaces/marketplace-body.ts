import 'server-only';

import { type NextRequest, NextResponse } from 'next/server';
import type { UpdateMarketplaceRequest } from '@keelgate/shared/api';

export type MarketplaceBody = UpdateMarketplaceRequest & { slug?: string };

const FIELDS = ['slug', 'origin', 'owner', 'repo', 'ref', 'integration'] as const;

/** The known fields of a Marketplace write, or null when one is not a string. */
export async function readMarketplaceBody(req: NextRequest): Promise<MarketplaceBody | null> {
  const body: unknown = await req.json().catch(() => null);
  if (typeof body !== 'object' || body === null) return null;
  const record = body as Record<string, unknown>;
  const present = FIELDS.filter((field) => record[field] !== undefined);
  if (present.some((field) => typeof record[field] !== 'string')) return null;
  const origin = record.origin;
  if (origin !== undefined && origin !== 'internal' && origin !== 'external') return null;
  return Object.fromEntries(present.map((field) => [field, record[field]])) as MarketplaceBody;
}

export function invalidMarketplaceBody() {
  return NextResponse.json(
    { code: 'invalid_request', message: 'The request body is not a Marketplace.' },
    { status: 400 },
  );
}
