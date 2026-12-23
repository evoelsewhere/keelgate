import { afterEach, describe, expect, it, vi } from 'vitest';

vi.mock('server-only', () => ({}));
vi.mock('@keelgate/server/config', () => ({ config: { policyServiceUrl: 'http://policy' } }));

const { fetchAllGrants } = await import('./policy-server');

const answer = (grants: unknown[], total: number) =>
  new Response(JSON.stringify({ grants, total }), { status: 200 });

describe('fetchAllGrants', () => {
  afterEach(() => vi.unstubAllGlobals());

  // The API orders by principal, so the newest grant can be on any page.
  it('reads every page of grants', async () => {
    const fetched = vi
      .fn()
      .mockResolvedValueOnce(answer([{ id: 'a' }], 2))
      .mockResolvedValueOnce(answer([{ id: 'b' }], 2));
    vi.stubGlobal('fetch', fetched);

    expect(await fetchAllGrants('token', 'ten_1')).toEqual({
      ok: true,
      data: [{ id: 'a' }, { id: 'b' }],
    });
    expect(String(fetched.mock.calls[1]?.[0])).toContain('limit=1000&offset=1000');
  });

  it('fails as a whole when a page fails', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    vi.stubGlobal(
      'fetch',
      vi
        .fn()
        .mockResolvedValueOnce(answer([{ id: 'a' }], 2))
        .mockResolvedValueOnce(new Response('down', { status: 503 })),
    );

    expect(await fetchAllGrants('token', 'ten_1')).toMatchObject({ ok: false, status: 503 });
  });
});
