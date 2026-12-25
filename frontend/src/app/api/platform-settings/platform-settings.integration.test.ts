/** Integration tests for the platform settings BFF. MSW stands in for identity. */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { http, HttpResponse } from 'msw';
import { NextRequest } from 'next/server';
import { server } from '@keelgate/test-utils';

vi.mock('@keelgate/server/config', () => ({
  config: { keelgateApiUrl: 'http://test-identity' },
}));
vi.mock('@keelgate/server/session', () => ({
  getSession: vi.fn().mockResolvedValue({ accessToken: 'token' }),
  isSessionValid: vi.fn().mockReturnValue(true),
}));

import { GET } from './route';
import { DELETE, PUT } from './[key]/route';
import { POST } from './theme-assets/route';
import { GET as serveAsset } from '../../theme-assets/[name]/route';
import { config as proxyConfig } from '../../../proxy';

const SETTINGS = 'http://test-identity/identity/platform-settings';
const request = (method: string, body?: unknown) =>
  new NextRequest('http://localhost/api/platform-settings', {
    method,
    ...(body !== undefined && { body: JSON.stringify(body) }),
  });
const key = (name: string) => ({ params: Promise.resolve({ key: name }) });

let writes: unknown[];

beforeEach(() => {
  writes = [];
  vi.stubEnv('KEELGATE_THEME_DIR', '/nowhere/theme');
  vi.spyOn(console, 'info').mockImplementation(() => {});
  server.use(
    http.put(`${SETTINGS}/:key`, async ({ request: req }) => {
      writes.push(await req.json());
      return HttpResponse.json({ key: 'theme', version: 2 });
    }),
    http.delete(`${SETTINGS}/:key`, () => HttpResponse.json({ key: 'theme', version: 3 })),
  );
});

afterEach(() => {
  vi.unstubAllEnvs();
  vi.restoreAllMocks();
});

describe('platform settings BFF', () => {
  it('does not send a theme with errors to identity', async () => {
    const res = await PUT(request('PUT', { value: 'nope: 1', version: 0 }), key('theme'));
    expect(res.status).toBe(400);
    const body = (await res.json()) as { code: string; errors: { path: string }[] };
    expect(body.code).toBe('invalid_theme');
    expect(body.errors.map((e) => e.path)).toContain('nope');
    expect(writes).toEqual([]);
  });

  it('saves a theme that passes, as it was written', async () => {
    const value = 'keelgateVersion: "1.0.0" # ours\n';
    const res = await PUT(request('PUT', { value, version: 1 }), key('theme'));
    expect(res.status).toBe(200);
    expect(writes).toEqual([{ value, version: 1 }]);
  });

  it('knows only the four settings', async () => {
    const res = await DELETE(request('DELETE'), key('../tokens'));
    expect(res.status).toBe(404);
  });

  it('passes on that another organization manages the platform', async () => {
    server.use(
      http.get(SETTINGS, () =>
        HttpResponse.json({ code: 'not_platform_tenant', message: 'no' }, { status: 403 }),
      ),
    );
    const res = await GET(request('GET'));
    expect(res.status).toBe(403);
    expect(await res.json()).toMatchObject({ code: 'not_platform_tenant' });
  });

  it('passes on when the last backup was made, and none for an older identity service', async () => {
    const last = async (body: object) => {
      server.use(http.get(SETTINGS, () => HttpResponse.json({ settings: [], ...body })));
      const { data } = (await (await GET(request('GET'))).json()) as { data: object };
      return (data as { last_backup: unknown }).last_backup;
    };
    expect(await last({ last_backup: { at: '2026-12-25T03:00:00Z' } })).toEqual({
      at: '2026-12-25T03:00:00Z',
    });
    expect(await last({ last_backup: null })).toBeNull();
    expect(await last({})).toBeNull();
  });

  it('says why a saved theme is not in use and names who saved it', async () => {
    server.use(
      http.get(SETTINGS, () =>
        HttpResponse.json({
          settings: [{ key: 'theme', value: 'nope: 1', updated_by: 'usr_1', version: 1 }],
        }),
      ),
      http.get('http://test-identity/identity/users/names', () =>
        HttpResponse.json({ users: [{ id: 'usr_1', display_name: 'Dana' }] }),
      ),
    );
    const res = await GET(request('GET'));
    const { data } = (await res.json()) as {
      data: { theme_file: boolean; theme_errors: unknown[]; settings: object[] };
    };
    expect(data.theme_file).toBe(false);
    expect(data.theme_errors.length).toBeGreaterThan(0);
    expect(data.settings[0]).toMatchObject({ updated_by_name: 'Dana' });
  });

  it('does not save a theme that names an uploaded file that is gone', async () => {
    vi.stubEnv('KEELGATE_APP_URL', 'https://console.test');
    server.use(http.head(`${ASSETS}/${NAME}`, () => new HttpResponse(null, { status: 404 })));
    const theme = (host: string) =>
      `keelgateVersion: "1.0.0"\nslots:\n  logo:\n    dark: https://${host}/theme-assets/${NAME}\n`;
    const save = (value: string) => PUT(request('PUT', { value, version: 1 }), key('theme'));
    const res = await save(theme('console.test'));
    expect(res.status).toBe(400);
    expect(await res.json()).toMatchObject({ errors: [{ path: 'slots.logo.dark' }] });
    expect(writes).toEqual([]);
    // The file of another host is that host's concern.
    expect((await save(theme('other.test'))).status).toBe(200);
  });
});

const ASSETS = 'http://test-identity/identity/theme-assets';
const NAME = `${'a'.repeat(64)}.svg`;

describe('uploading a file for the theme', () => {
  const upload = (body: BodyInit = '<svg/>') =>
    POST(
      new NextRequest('https://console.test/api/platform-settings/theme-assets', {
        method: 'POST',
        body,
      }),
    );

  it('hands the bytes to identity and answers with the address of the console', async () => {
    vi.stubEnv('KEELGATE_APP_URL', 'https://console.test');
    let sent = '';
    server.use(
      http.post(`${SETTINGS}/theme-assets`, async ({ request: req }) => {
        expect(req.headers.get('authorization')).toBe('Bearer token');
        sent = await req.text();
        return HttpResponse.json({ name: NAME, size: 6 }, { status: 201 });
      }),
    );
    const res = await upload();
    expect(res.status).toBe(201);
    expect(sent).toBe('<svg/>');
    expect(await res.json()).toEqual({
      data: { url: `https://console.test/theme-assets/${NAME}`, name: NAME, size: 6 },
    });
  });

  it('passes on why identity refused it', async () => {
    vi.stubEnv('KEELGATE_APP_URL', 'https://console.test');
    server.use(
      http.post(`${SETTINGS}/theme-assets`, () =>
        HttpResponse.json(
          { code: 'invalid_field', message: 'the SVG has a script' },
          { status: 400 },
        ),
      ),
    );
    const res = await upload();
    expect(res.status).toBe(400);
    expect(await res.json()).toMatchObject({ message: 'the SVG has a script' });
  });

  it('refuses more than 2 MB, and a console without https', async () => {
    vi.stubEnv('KEELGATE_APP_URL', 'http://console.test');
    expect((await upload(new Uint8Array(2 * 1024 * 1024 + 1))).status).toBe(413);
    const res = await upload();
    expect(res.status).toBe(409);
    expect(await res.json()).toMatchObject({ code: 'https_required' });
  });
});

describe('serving a file of the theme', () => {
  const get = (name: string) =>
    serveAsset(new Request('https://console.test/'), { params: Promise.resolve({ name }) });

  it('answers with the headers that keep an SVG harmless', async () => {
    server.use(http.get(`${ASSETS}/${NAME}`, () => HttpResponse.text('<svg/>')));
    const res = await get(NAME);
    expect(await res.text()).toBe('<svg/>');
    expect(Object.fromEntries(res.headers)).toMatchObject({
      'content-type': 'image/svg+xml',
      'cache-control': 'public, max-age=31536000, immutable',
      'x-content-type-options': 'nosniff',
      'content-security-policy':
        "default-src 'none'; style-src 'unsafe-inline'; img-src data:; sandbox",
    });
  });

  it('keeps no failure, and asks identity for no other name', async () => {
    server.use(http.get(`${ASSETS}/${NAME}`, () => new HttpResponse(null, { status: 503 })));
    const failed = await get(NAME);
    expect(failed.status).toBe(502);
    expect(failed.headers.get('cache-control')).toBe('no-store');
    expect((await get('../appearance')).status).toBe(404);
  });

  it('is left out by the proxy, so that the sign-in page has it', () => {
    const matcher = new RegExp(`^${proxyConfig.matcher[0]}$`);
    expect(matcher.test(`/theme-assets/${'a'.repeat(64)}.woff2`)).toBe(false);
    expect(matcher.test('/settings/platform')).toBe(true);
  });
});
