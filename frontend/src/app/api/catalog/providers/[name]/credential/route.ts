import 'server-only';
import type { NextRequest, NextResponse } from 'next/server';
import { forwardNamedProvider } from '../../_lib/forward';

export async function PUT(
  request: NextRequest,
  { params }: { params: Promise<{ name: string }> },
): Promise<NextResponse> {
  return forwardNamedProvider((await params).name, '/credential', { method: 'PUT', request });
}
