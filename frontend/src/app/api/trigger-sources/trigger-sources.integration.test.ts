/**
 * Integration tests for POST /api/trigger-sources and PATCH and DELETE /api/trigger-sources/[id].
 *
 * Both routes copy an explicit list of fields to keelgate-triggers, so the
 * write-only signing secret needs a test that each route forwards it.
 */
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { http, HttpResponse } from 'msw';
import { NextRequest } from 'next/server';
import { server } from '@keelgate/test-utils';

vi.mock('@keelgate/server/config', () => ({
  config: { keelgateTriggersUrl: 'http://test-triggers-svc' },
}));

vi.mock('@keelgate/server/session', () => ({
  getSession: vi.fn(),
  isSessionValid: vi.fn().mockReturnValue(true),
}));

import { POST } from './route';
import { PATCH, DELETE } from './[id]/route';
import { getSession } from '@keelgate/server/session';

const SOURCES_URL = 'http://test-triggers-svc/trigger-sources';

/** A generic source whose sender signs with HMAC and may issue its own secret. */
const GENERIC_HMAC = {
  verification: { method: 'hmac_sha256', header: 'X-Signature', encoding: 'hex' },
};

function makeSession() {
  return {
    user: { sub: 'test-sub', email: 'test@keelgate.test', name: 'Test' },
    accessToken: 'test-access-token',
    refreshToken: 'test-refresh',
    expiresAt: Math.floor(Date.now() / 1000) + 3600,
    tenantId: 'test-tenant',
    permissions: { scopes: ['triggers:write'], evaluatedAt: 0 },
  };
}

function makeRequest(method: string, url: string, body: unknown): NextRequest {
  return new NextRequest(url, {
    method,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
}

describe('trigger source routes', () => {
  beforeEach(() => {
    vi.mocked(getSession).mockResolvedValue(makeSession() as never);
  });

  it('forwards signing_secret on create', async () => {
    let received: Record<string, unknown> | undefined;
    server.use(
      http.post(SOURCES_URL, async ({ request }) => {
        received = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({ id: 'src-1', webhook_path: '/x' }, { status: 201 });
      }),
    );

    const res = await POST(
      makeRequest('POST', 'http://localhost/api/trigger-sources', {
        name: 'issue-tracker',
        provider: 'generic',
        config: GENERIC_HMAC,
        signing_secret: 'sender-secret',
      }),
      { params: Promise.resolve({}) } as never,
    );

    expect(res.status).toBe(201);
    expect(received).toEqual({
      name: 'issue-tracker',
      provider: 'generic',
      config: GENERIC_HMAC,
      signing_secret: 'sender-secret',
    });
  });

  it('omits signing_secret on create when the request has none', async () => {
    let received: Record<string, unknown> | undefined;
    server.use(
      http.post(SOURCES_URL, async ({ request }) => {
        received = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({ id: 'src-1', webhook_path: '/x' }, { status: 201 });
      }),
    );

    await POST(
      makeRequest('POST', 'http://localhost/api/trigger-sources', {
        name: 'prod-alertmanager',
        provider: 'alertmanager',
      }),
      { params: Promise.resolve({}) } as never,
    );

    expect(received).not.toHaveProperty('signing_secret');
  });

  it('forwards signing_secret with a rotation', async () => {
    let received: Record<string, unknown> | undefined;
    server.use(
      http.patch(`${SOURCES_URL}/src-1`, async ({ request }) => {
        received = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({ id: 'src-1', webhook_path: '/x' });
      }),
    );

    const res = await PATCH(
      makeRequest('PATCH', 'http://localhost/api/trigger-sources/src-1', {
        rotate_secret: true,
        signing_secret: 'new-sender-secret',
      }),
      { params: Promise.resolve({ id: 'src-1' }) } as never,
    );

    expect(res.status).toBe(200);
    expect(received).toEqual({ rotate_secret: true, signing_secret: 'new-sender-secret' });
  });

  it('forwards an attribution block, including the empty one that removes it', async () => {
    const received: Record<string, unknown>[] = [];
    server.use(
      http.patch(`${SOURCES_URL}/src-1`, async ({ request }) => {
        received.push((await request.json()) as Record<string, unknown>);
        return HttpResponse.json({ id: 'src-1', webhook_path: '/x' });
      }),
    );
    const attribution = { links: [{ label: 'Issue', url: 'https://t.example.com/{{ data.id }}' }] };

    for (const body of [{ attribution }, { attribution: {} }]) {
      const res = await PATCH(
        makeRequest('PATCH', 'http://localhost/api/trigger-sources/src-1', body),
        {
          params: Promise.resolve({ id: 'src-1' }),
        } as never,
      );
      expect(res.status).toBe(200);
    }
    expect(received).toEqual([{ attribution }, { attribution: {} }]);
  });
});

describe('DELETE /api/trigger-sources/[id]', () => {
  beforeEach(() => {
    vi.mocked(getSession).mockResolvedValue(makeSession() as never);
  });

  const remove = () =>
    DELETE(new NextRequest('http://localhost/api/trigger-sources/src-1', { method: 'DELETE' }), {
      params: Promise.resolve({ id: 'src-1' }),
    } as never);

  it('deletes the source and answers 204', async () => {
    let called = false;
    server.use(
      http.delete(`${SOURCES_URL}/src-1`, () => {
        called = true;
        return new HttpResponse(null, { status: 204 });
      }),
    );

    const res = await remove();

    expect(res.status).toBe(204);
    expect(called).toBe(true);
  });

  it("passes on the service's refusal", async () => {
    server.use(
      http.delete(`${SOURCES_URL}/src-1`, () =>
        HttpResponse.json(
          { code: 'managed_by_resource', message: 'managed by a resource' },
          { status: 409 },
        ),
      ),
    );

    const res = await remove();

    expect(res.status).toBe(409);
    expect(await res.json()).toMatchObject({ code: 'managed_by_resource' });
  });
});
