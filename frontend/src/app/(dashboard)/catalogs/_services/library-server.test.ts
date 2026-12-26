/** Unit tests for the read of the library: both kinds whole, and what shows when a part fails. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { SkillSummary } from '@keelgate/shared/api';
import { ApiError } from '@keelgate/server/api-error';

const { fetchSkills, fetchPlugins, fetchBundles, agentsGet } = vi.hoisted(() => ({
  fetchSkills: vi.fn(),
  fetchPlugins: vi.fn(),
  fetchBundles: vi.fn(),
  agentsGet: vi.fn(),
}));
vi.mock('@keelgate/server/skills-client', () => ({ fetchSkills, fetchPlugins, fetchBundles }));
vi.mock('@keelgate/server/agents-client', () => ({ agentsClient: () => ({ get: agentsGet }) }));

import { WHOLE_LIBRARY, type LibraryBrowse } from '../_types';
import { loadLibrary } from './library-server';

const ALL = Array.from(
  { length: 230 },
  (_, i) =>
    ({
      marketplace: 'team',
      path: `skills/${i}`,
      name: `s${i}`,
      title: `Skill ${String(i).padStart(3, '0')}`,
      description: '',
    }) as SkillSummary,
);
const PLUGIN = { source: 'official', name: 'zed', title: 'Zed', description: '' };
const down = new ApiError(503, 'unavailable', 'down');

const load = async (browse: Partial<LibraryBrowse> = {}, favourites: string[] = []) => {
  const result = await loadLibrary('token', { ...WHOLE_LIBRARY, ...browse }, favourites);
  if (!result.ok) throw new Error(result.message);
  return result.data;
};

beforeEach(() => {
  vi.spyOn(console, 'error').mockImplementation(() => {});
  for (const mock of [fetchSkills, fetchPlugins, fetchBundles, agentsGet]) mock.mockReset();
  fetchSkills.mockImplementation(
    (_: string, { offset, limit }: { offset: number; limit: number }) =>
      Promise.resolve({ skills: ALL.slice(offset, offset + limit), total: ALL.length }),
  );
  fetchPlugins.mockResolvedValue({ plugins: [PLUGIN] });
  fetchBundles.mockResolvedValue({
    bundles: [
      { slug: 'kit', name: 'Kit', skills: [], plugins: [{ ...PLUGIN, skills: [ALL[7]] }] },
      { slug: 'idle', name: 'Idle', skills: [ALL[8]], plugins: [] },
    ],
  });
  agentsGet.mockResolvedValue({
    agent_types: [{ slug: 'coder', name: 'Coder', bundles: ['kit'] }],
  });
});

describe('loadLibrary', () => {
  it('reads every step of the skills, and has the plugin after them on the last page', async () => {
    const page = await load({ page: 24 });

    expect(fetchSkills.mock.calls.map(([, query]) => query.offset)).toEqual([0, 100, 200]);
    expect(page).toMatchObject({ total: 231, offset: 230, kinds: { skill: 230, plugin: 1 } });
    expect(page.items.map((i) => i.title)).toEqual(['Zed']);
  });

  it('says who has what from the bundles and the agents, with one request for each', async () => {
    const page = await load({ show: 'used' });

    expect(page.items.map((i) => [i.title, i.agents])).toEqual([
      ['Skill 007', [{ slug: 'coder', name: 'Coder' }]],
      ['Zed', [{ slug: 'coder', name: 'Coder' }]],
    ]);
    expect(page.usageKnown).toBe(true);
    expect(fetchBundles).toHaveBeenCalledTimes(1);
    expect(agentsGet).toHaveBeenCalledTimes(1);
  });

  it('sends the search to both kinds', async () => {
    await load({ search: 'review' });
    expect(fetchSkills).toHaveBeenCalledWith(
      'token',
      expect.objectContaining({ search: 'review' }),
    );
    expect(fetchPlugins).toHaveBeenCalledWith('token', { search: 'review' });
  });

  it('shows the plugins when the skills fail, and the skills when the plugins do', async () => {
    fetchSkills.mockRejectedValueOnce(down);
    expect(await load()).toMatchObject({
      total: 1,
      failures: [{ kind: 'skill', message: 'Could not load the skills. Try again.' }],
    });

    fetchPlugins.mockRejectedValueOnce(down);
    expect(await load()).toMatchObject({ total: 230, failures: [{ kind: 'plugin' }] });
  });

  it('names a source that was left out', async () => {
    fetchSkills.mockResolvedValue({
      skills: [],
      total: 0,
      failures: [{ marketplace: 'broken', message: 'No credential.' }],
    });
    expect((await load()).failures).toEqual([
      { kind: 'skill', source: 'broken', message: 'No credential.' },
    ]);
  });

  it('fails when neither kind can be read', async () => {
    fetchSkills.mockRejectedValue(new ApiError(403, 'forbidden', 'raw'));
    fetchPlugins.mockRejectedValue(new ApiError(403, 'forbidden', 'raw'));
    expect(await loadLibrary('token', WHOLE_LIBRARY, [])).toEqual({
      ok: false,
      status: 403,
      message: 'You do not have access to the skills.',
    });
  });

  it('shows the list without the agents, and refuses the filter that needs them', async () => {
    agentsGet.mockRejectedValue(down);

    const page = await load();
    expect(page).toMatchObject({ total: 231, usageKnown: false, failures: [] });
    expect(page.items.every((i) => i.agents === null)).toBe(true);
    expect(await loadLibrary('token', { ...WHOLE_LIBRARY, show: 'unused' }, [])).toMatchObject({
      ok: false,
      status: 503,
    });
  });

  it('says so when the bundles cannot be read', async () => {
    fetchBundles.mockRejectedValue(down);
    expect(await load()).toMatchObject({
      total: 231,
      usageKnown: false,
      failures: [{ kind: 'bundle' }],
    });
  });
});
