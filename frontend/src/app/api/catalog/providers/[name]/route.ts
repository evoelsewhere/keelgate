import 'server-only';
import type { NextRequest, NextResponse } from 'next/server';
import { forwardNamedProvider } from '../_lib/forward';

type Params = Promise<{ name: string }>;

export async function PUT(
  request: NextRequest,
  { params }: { params: Params },
): Promise<NextResponse> {
  return forwardNamedProvider((await params).name, '', { method: 'PUT', request });
}

export async function DELETE(
  _req: NextRequest,
  { params }: { params: Params },
): Promise<NextResponse> {
  return forwardNamedProvider((await params).name, '', { method: 'DELETE' });
}
