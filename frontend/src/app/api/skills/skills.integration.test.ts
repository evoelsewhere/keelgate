/** Integration tests for the /api/skills and /api/skills/library BFF routes over a stubbed skills-service client. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { NextRequest } from 'next/server';
import { ApiError } from '@keelgate/server/api-error';

const mocks = vi.hoisted(() => ({
  fetchSkills: vi.fn(),
  fetchPlugins: vi.fn(),
  fetchBundles: vi.fn(),
  readPreferences: vi.fn(),
}));
vi.mock('../../(dashboard)/_preferences/preferences-server', () => ({
  readPreferences: mocks.readPreferences,
}));
vi.mock('@keelgate/server/session', () => ({
  getSession: vi.fn().mockResolvedValue({ accessToken: 'test-token' }),
  isSessionValid: vi.fn().mockReturnValue(true),
}));
vi.mock('@keelgate/server/config', () => ({ config: { keelgateApiUrl: 'http://test-identity' } }));
vi.mock('@keelgate/server/agents-client', () => ({
  agentsClient: () => ({ get: async () => ({ agent_types: [] }) }),
}));
vi.mock('@keelgate/server/skills-client', () => ({
  fetchSkills: mocks.fetchSkills,
  fetchPlugins: mocks.fetchPlugins,
  fetchBundles: mocks.fetchBundles,
}));
import { GET } from './route';
import { GET as library } from './library/route';

const call = (query: string) => GET(new NextRequest(`http://localhost/api/skills?${query}`));
const callLibrary = (query: string) =>
  library(new NextRequest(`http://localhost/api/skills/library?${query}`));

beforeEach(() => {
  mocks.fetchSkills.mockReset();
  vi.spyOn(console, 'error').mockImplementation(() => {});
});

describe('GET /api/skills', () => {
  it('forwards one page request, dropping a short search and an invalid page', async () => {
    const page = { skills: [], total: 0, offset: 0, limit: 10 };
    mocks.fetchSkills.mockResolvedValue(page);

    const res = await call('search=pd&page=x');

    expect(await res.json()).toEqual({ data: page });
    expect(mocks.fetchSkills).toHaveBeenCalledExactlyOnceWith('test-token', {
      marketplace: '',
      keys: [],
      search: '',
      offset: 0,
      limit: 10,
    });
  });

  it('passes an upstream refusal through', async () => {
    mocks.fetchSkills.mockRejectedValueOnce(new ApiError(403, 'forbidden', 'raw'));
    expect((await call('page=1')).status).toBe(403);
  });
});

describe('GET /api/skills/library', () => {
  const skill = (path: string) => ({ marketplace: 'a', path, name: path, title: path });

  beforeEach(() => {
    mocks.fetchSkills.mockResolvedValue({ skills: [skill('lint'), skill('pdf')], total: 2 });
    mocks.fetchPlugins.mockResolvedValue({ plugins: [{ source: 'b', name: 'kit', title: 'Kit' }] });
    mocks.fetchBundles.mockResolvedValue({ bundles: [] });
  });

  it('answers both kinds in one order, under the filters of the query', async () => {
    const all = await (await callLibrary('')).json();
    expect(all.data.items.map((i: { title: string }) => i.title)).toEqual(['Kit', 'lint', 'pdf']);
    expect(all.data).toMatchObject({ total: 3, kinds: { skill: 2, plugin: 1 } });

    const plugins = await (await callLibrary('type=plugins')).json();
    expect(plugins.data).toMatchObject({ total: 1, kinds: { skill: 2, plugin: 1 } });
  });

  it('takes the favourites from the stored preferences, not from the request', async () => {
    mocks.readPreferences.mockResolvedValue({ skills: { favouriteSkills: ['a:pdf'] } });

    const res = await callLibrary('favourites=1&keys=a%3Alint');

    expect((await res.json()).data.items.map((i: { title: string }) => i.title)).toEqual(['pdf']);
  });

  it('does not say that there are no favourites when they could not be read', async () => {
    mocks.readPreferences.mockResolvedValue(null);
    expect((await callLibrary('favourites=1')).status).toBe(503);
    expect((await callLibrary('')).status).toBe(200);
  });

  it('fails when neither kind can be read', async () => {
    mocks.fetchSkills.mockRejectedValue(new ApiError(403, 'forbidden', 'raw'));
    mocks.fetchPlugins.mockRejectedValue(new ApiError(403, 'forbidden', 'raw'));
    expect((await callLibrary('')).status).toBe(403);
  });
});
