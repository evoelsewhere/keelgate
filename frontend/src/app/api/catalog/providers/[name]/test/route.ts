import 'server-only';
import type { NextRequest, NextResponse } from 'next/server';
import { forwardNamedProvider, TEST_TIMEOUT_MS } from '../../_lib/forward';

export async function POST(
  request: NextRequest,
  { params }: { params: Promise<{ name: string }> },
): Promise<NextResponse> {
  return forwardNamedProvider((await params).name, '/test', {
    method: 'POST',
    request,
    timeoutMs: TEST_TIMEOUT_MS,
  });
}
