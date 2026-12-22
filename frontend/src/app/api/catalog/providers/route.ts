import 'server-only';
import type { NextRequest, NextResponse } from 'next/server';
import { forwardProvider } from './_lib/forward';

export async function GET(): Promise<NextResponse> {
  return forwardProvider('/providers', { method: 'GET' });
}

export async function POST(request: NextRequest): Promise<NextResponse> {
  return forwardProvider('/providers', { method: 'POST', request });
}
