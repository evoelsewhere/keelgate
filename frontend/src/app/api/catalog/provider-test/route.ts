import 'server-only';
import type { NextRequest, NextResponse } from 'next/server';
import { forwardProvider, TEST_TIMEOUT_MS } from '../providers/_lib/forward';

/**
 * Tests a provider that is not saved. It is not at `providers/test`, which would
 * hide the routes of a provider named `test`.
 */
export async function POST(request: NextRequest): Promise<NextResponse> {
  return forwardProvider('/providers/test', {
    method: 'POST',
    request,
    timeoutMs: TEST_TIMEOUT_MS,
  });
}
