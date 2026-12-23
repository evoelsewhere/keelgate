/** The BFF routes of skill sources, previews and uploads over a mocked skills-service. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { http, HttpResponse } from 'msw';
import { NextRequest } from 'next/server';
import { server } from '@keelgate/test-utils';

vi.mock('@keelgate/server/config', () => ({
  config: { skillsServiceUrl: 'http://skills.test/v1' },
}));
vi.mock('@keelgate/server/session', () => ({
  getSession: vi.fn().mockResolvedValue({ accessToken: 'test-token' }),
  isSessionValid: vi.fn().mockReturnValue(true),
}));

import { config as proxyConfig } from '../../../proxy';
import { POST as upload, MAX_UPLOAD_BYTES } from './uploads/route';
import { GET as download } from './sources/[slug]/archive/[...path]/route';
import { DELETE as remove, PUT as update } from './sources/[slug]/route';
import { GET as plugin } from './drafts/[id]/plugins/[name]/route';
import { GET as draftFile } from './drafts/[id]/plugins/[name]/file/route';
import { POST as accept } from './drafts/[id]/accept/route';

const post = (body: BodyInit, headers: Record<string, string>) =>
  new NextRequest('http://localhost/api/skills/uploads', {
    method: 'POST',
    body,
    headers,
    duplex: 'half',
  } as ConstructorParameters<typeof NextRequest>[1]);

const FORM = { 'content-type': 'multipart/form-data; boundary=b' };

const chunks = (count: number, size: number) => {
  let sent = 0;
  return new ReadableStream<Uint8Array>({
    pull(controller) {
      if (sent++ === count) controller.close();
      else controller.enqueue(new Uint8Array(size));
    },
  });
};

let received: { type: string | null; auth: string | null; body: string }[];

beforeEach(() => {
  received = [];
  server.use(
    http.post('http://skills.test/v1/skill-uploads', async ({ request }) => {
      received.push({
        type: request.headers.get('content-type'),
        auth: request.headers.get('authorization'),
        body: await request.text(),
      });
      return HttpResponse.json({ id: 'draft-1' }, { status: 201 });
    }),
  );
});

describe('POST /api/skills/uploads', () => {
  it('passes the form on as it is, with the session’s token', async () => {
    const res = await upload(post('--b\r\ncontent\r\n--b--', FORM));

    expect(res.status).toBe(201);
    expect(await res.json()).toEqual({ data: { id: 'draft-1' } });
    expect(received).toEqual([
      { type: FORM['content-type'], auth: 'Bearer test-token', body: '--b\r\ncontent\r\n--b--' },
    ]);
  });

  it('refuses a body that is not a form', async () => {
    const res = await upload(post('{}', { 'content-type': 'application/json' }));

    expect(res.status).toBe(400);
    expect(received).toEqual([]);
  });

  it('refuses a length over the limit before reading it', async () => {
    const res = await upload(
      post('x', { ...FORM, 'content-length': String(MAX_UPLOAD_BYTES + 1) }),
    );

    expect(res.status).toBe(413);
    expect(received).toEqual([]);
  });

  it('stops a body without a length once it passes the limit', async () => {
    const res = await upload(post(chunks(35, 1024 * 1024), FORM));

    expect(res.status).toBe(413);
    expect(await res.json()).toMatchObject({ code: 'too_large' });
  });

  it('is left out of the proxy, which cuts a body at 10 MB, and no other route is', () => {
    const matches = (path: string) => new RegExp(`^${proxyConfig.matcher[0]}$`).test(path);

    expect(matches('/api/skills/uploads')).toBe(false);
    expect(matches('/api/skills/uploads/skills/triage')).toBe(true);
    expect(matches('/api/skills/drafts')).toBe(true);
    expect(matches('/skills')).toBe(true);
  });
});

describe('download', () => {
  it('answers an attachment that the browser never renders', async () => {
    server.use(
      http.get('http://skills.test/v1/skill-sources/uploads/archive/triage', () =>
        HttpResponse.text('PK', { headers: { 'content-type': 'text/html' } }),
      ),
    );

    const res = await download(new NextRequest('http://localhost/x'), {
      params: Promise.resolve({ slug: 'uploads', path: ['triage'] }),
    });

    expect(res.headers.get('content-type')).toBe('application/zip');
    expect(res.headers.get('content-disposition')).toBe('attachment; filename="triage.zip"');
    expect(res.headers.get('x-content-type-options')).toBe('nosniff');
    expect(await res.text()).toBe('PK');
  });

  it('refuses a path that would leave the route', async () => {
    const res = await download(new NextRequest('http://localhost/x'), {
      params: Promise.resolve({ slug: 'uploads', path: ['..', 'secrets'] }),
    });

    expect(res.status).toBe(404);
  });
});

describe('refusals of skills-service', () => {
  it('keeps the status, code and message', async () => {
    server.use(
      http.delete('http://skills.test/v1/skill-sources/acme', () =>
        HttpResponse.json(
          { code: 'in_use', message: 'Bundles hold these skills: docs.' },
          { status: 409 },
        ),
      ),
      http.get('http://skills.test/v1/skill-drafts/d1/plugins/a%2Fb', () =>
        HttpResponse.json({ code: 'not_found', message: 'Preview expired.' }, { status: 404 }),
      ),
    );

    const held = await remove(new NextRequest('http://localhost/x', { method: 'DELETE' }), {
      params: Promise.resolve({ slug: 'acme' }),
    });
    const gone = await plugin(new NextRequest('http://localhost/x'), {
      params: Promise.resolve({ id: 'd1', name: 'a/b' }),
    });

    expect(held.status).toBe(409);
    expect(await held.json()).toEqual({
      code: 'in_use',
      message: 'Bundles hold these skills: docs.',
    });
    expect(gone.status).toBe(404);
  });

  it('sends a change as a PUT', async () => {
    let body: unknown;
    server.use(
      http.put('http://skills.test/v1/skill-sources/acme', async ({ request }) => {
        body = await request.json();
        return HttpResponse.json({ slug: 'acme' });
      }),
    );

    await update(
      new NextRequest('http://localhost/x', { method: 'PUT', body: '{"version":2,"name":"A"}' }),
      { params: Promise.resolve({ slug: 'acme' }) },
    );

    expect(body).toEqual({ version: 2, name: 'A' });
  });
});

describe('a file of a preview', () => {
  it('asks skills-service for the file of that skill', async () => {
    let asked = '';
    server.use(
      http.get('http://skills.test/v1/skill-drafts/d1/plugins/docs/file', ({ request }) => {
        asked = new URL(request.url).search;
        return HttpResponse.json({ path: 'ref/a&b.md', content: 'text' });
      }),
    );
    const query = new URLSearchParams({ skill: 'skills/pdf', file: 'ref/a&b.md' });

    const res = await draftFile(new NextRequest(`http://localhost/api/x?${query}`), {
      params: Promise.resolve({ id: 'd1', name: 'docs' }),
    });

    expect(await res.json()).toEqual({ data: { path: 'ref/a&b.md', content: 'text' } });
    expect(asked).toBe(`?${query}`);
  });
});

it('reads a file of a previewed plugin and passes accepted programs on', async () => {
  const asked: string[] = [];
  server.use(
    http.get('http://skills.test/v1/skill-drafts/d1/plugins/p/file', ({ request }) => {
      asked.push(new URL(request.url).search);
      return HttpResponse.json({ path: 'a.sh', content: 'x' });
    }),
    http.post('http://skills.test/v1/skill-drafts/d1/accept', async ({ request }) => {
      asked.push(await request.text());
      return HttpResponse.json({});
    }),
  );

  const res = await draftFile(new NextRequest('http://localhost/x?skill=&file=a.sh'), {
    params: Promise.resolve({ id: 'd1', name: 'p' }),
  });
  const body = JSON.stringify({ plugins: [{ name: 'p', programs: [{ id: 'h', digest: 'd' }] }] });
  await accept(new NextRequest('http://localhost/x', { method: 'POST', body }), {
    params: Promise.resolve({ id: 'd1' }),
  });

  expect(res.headers.get('cache-control')).toBe('private, no-store');
  expect(asked).toEqual(['?skill=&file=a.sh', body]);
});
