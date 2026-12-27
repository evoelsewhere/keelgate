import 'server-only';
import { type NextRequest, NextResponse } from 'next/server';
import { withAuth } from '@keelgate/server/route-helpers';
import { config } from '@keelgate/server/config';

const PREFS_URL = () => `${config.keelgateApiUrl}/identity/preferences`;

/** Never an empty document: that is what a person with nothing saved has. */
const notRead = () =>
  NextResponse.json(
    { code: 'upstream_error', message: 'Failed to read preferences' },
    { status: 502 },
  );

export const GET = withAuth(async (_req, session) => {
  try {
    // No page waits for this read, so it has more time than the server's own.
    const res = await fetch(PREFS_URL(), {
      headers: { Authorization: `Bearer ${session.accessToken}` },
      cache: 'no-store',
      signal: AbortSignal.timeout(5000),
    });
    return res.ok ? NextResponse.json(await res.json()) : notRead();
  } catch {
    return notRead();
  }
});

export const PUT = withAuth(async (req: NextRequest, session) => {
  let body: string;
  try {
    body = await req.text();
  } catch {
    return NextResponse.json(
      { code: 'bad_request', message: 'Could not read request body' },
      { status: 400 },
    );
  }

  let res: Response;
  try {
    res = await fetch(PREFS_URL(), {
      method: 'PUT',
      headers: {
        Authorization: `Bearer ${session.accessToken}`,
        'Content-Type': 'application/json',
      },
      body,
    });
  } catch {
    return NextResponse.json(
      { code: 'upstream_error', message: 'Failed to save preferences' },
      { status: 502 },
    );
  }

  if (!res.ok) {
    const clientStatus = res.status >= 500 ? 502 : res.status;
    return NextResponse.json(
      { code: 'upstream_error', message: 'Failed to save preferences' },
      { status: clientStatus },
    );
  }

  return new NextResponse(null, { status: 204 });
});

export const DELETE = withAuth(async (_req, session) => {
  let res: Response;
  try {
    res = await fetch(PREFS_URL(), {
      method: 'DELETE',
      headers: { Authorization: `Bearer ${session.accessToken}` },
    });
  } catch {
    return NextResponse.json(
      { code: 'upstream_error', message: 'Failed to delete preferences' },
      { status: 502 },
    );
  }

  if (!res.ok) {
    const clientStatus = res.status >= 500 ? 502 : res.status;
    return NextResponse.json(
      { code: 'upstream_error', message: 'Failed to delete preferences' },
      { status: clientStatus },
    );
  }

  return new NextResponse(null, { status: 204 });
});
