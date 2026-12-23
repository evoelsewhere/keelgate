/** Integration tests for the /api/skills/marketplaces BFF routes over a stubbed client. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { NextRequest } from 'next/server';
import { ApiError } from '@keelgate/server/api-error';

const mocks = vi.hoisted(() => ({
  createMarketplace: vi.fn(),
  updateMarketplace: vi.fn(),
  deleteMarketplace: vi.fn(),
}));
vi.mock('@keelgate/server/session', () => ({
  getSession: vi.fn().mockResolvedValue({ accessToken: 'test-token' }),
  isSessionValid: vi.fn().mockReturnValue(true),
}));
vi.mock('@keelgate/server/skills-client', () => mocks);
import { POST } from './route';
import { DELETE, PATCH } from './[slug]/route';

const request = (method: string, body?: unknown, query = '') =>
  new NextRequest(`http://localhost/api/skills/marketplaces/team${query}`, {
    method,
    body: body === undefined ? undefined : JSON.stringify(body),
  });
const params = { params: Promise.resolve({ slug: 'team' }) };
const draft = {
  slug: 'team',
  origin: 'internal',
  owner: 'example-org',
  repo: 'skills',
  integration: 'github-main',
};

beforeEach(() => Object.values(mocks).forEach((m) => m.mockReset()));

describe('/api/skills/marketplaces', () => {
  it('creates with only the fields skills-service takes', async () => {
    mocks.createMarketplace.mockResolvedValue({ slug: 'team' });

    const res = await POST(request('POST', { ...draft, private_key: 'x' }));

    expect(res.status).toBe(201);
    expect(mocks.createMarketplace).toHaveBeenCalledExactlyOnceWith('test-token', {
      ...draft,
      ref: '',
    });
  });

  it('refuses a body with a missing or mistyped field', async () => {
    expect((await POST(request('POST', { ...draft, repo: undefined }))).status).toBe(400);
    expect((await PATCH(request('PATCH', { origin: 'other' }), params)).status).toBe(400);
    expect((await PATCH(request('PATCH', { slug: 'renamed' }), params)).status).toBe(400);
    expect(mocks.createMarketplace).not.toHaveBeenCalled();
    expect(mocks.updateMarketplace).not.toHaveBeenCalled();
  });

  it("passes a missing scope's 403 through", async () => {
    mocks.updateMarketplace.mockRejectedValue(new ApiError(403, 'forbidden', 'Not allowed.'));

    const res = await PATCH(request('PATCH', { ref: 'main' }), params);

    expect(res.status).toBe(403);
  });

  it('passes the bundle names of an unconfirmed delete, and nothing else', async () => {
    const bundles = [{ slug: 'review', name: 'Code review kit' }];
    mocks.deleteMarketplace.mockRejectedValue(
      new ApiError(409, 'marketplace_in_use', 'In use.', { bundles, internal: 'x' }),
    );

    const res = await DELETE(request('DELETE'), params);

    expect(res.status).toBe(409);
    expect(await res.json()).toEqual({
      code: 'marketplace_in_use',
      message: 'In use.',
      details: { bundles },
    });
    expect(mocks.deleteMarketplace).toHaveBeenCalledWith('test-token', 'team', false);
  });

  it('deletes on confirm', async () => {
    const res = await DELETE(request('DELETE', undefined, '?confirm=true'), params);

    expect(res.status).toBe(204);
    expect(mocks.deleteMarketplace).toHaveBeenCalledWith('test-token', 'team', true);
  });
});
