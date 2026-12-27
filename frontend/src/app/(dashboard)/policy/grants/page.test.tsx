/** Unit tests for the Grants route: which page it shows when the one asked for is not there. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { getSession, isSessionValid } from '@keelgate/server/session';
import { fetchGrants } from '../_services/policy-server';
import GrantsPage from './page';

vi.mock('next/navigation', () => ({
  redirect: (to: string) => {
    throw new Error(`redirect ${to}`);
  },
}));
vi.mock('@keelgate/server/session', () => ({ getSession: vi.fn(), isSessionValid: vi.fn() }));
vi.mock('../_services/policy-server', () => ({
  fetchGrants: vi.fn(),
  fetchVocabulary: async () => ({ ok: true, data: { scopes: [] } }),
  fetchStats: async () => ({ ok: true, data: { grants: { by_principal_type: {} } } }),
}));
vi.mock('../_services/grant-attribution', () => ({
  loadGrantAttribution: async () => ({
    patAttribution: {},
    userAttribution: {},
    sourceAttribution: {},
  }),
}));
vi.mock('../_components/grants-tab', () => ({ GrantsTab: () => null }));

beforeEach(() => {
  vi.mocked(isSessionValid).mockReturnValue(true);
  vi.mocked(getSession).mockResolvedValue({ accessToken: 'token', tenantId: 'acme' } as Awaited<
    ReturnType<typeof getSession>
  >);
});

/** Opens the route while `total` grants match, none of them on the page asked for. */
const open = (params: Record<string, string>, total: number) => {
  vi.mocked(fetchGrants).mockResolvedValue({
    ok: true,
    data: { grants: [], total, limit: 50, offset: 0 },
  });
  return GrantsPage({ searchParams: Promise.resolve(params) });
};

describe('GrantsPage past the last page', () => {
  it.each([
    ['the first page', { page: '2' }, 50, '/policy/grants'],
    ['the last page there is', { page: '9' }, 120, '/policy/grants?page=3'],
    ['the same type', { page: '4', type: 'HUMAN' }, 101, '/policy/grants?type=HUMAN&page=3'],
    ['no page of a type without grants', { page: '2', type: 'PAT' }, 0, '/policy/grants?type=PAT'],
  ])('goes to %s', async (_, params, total, to) => {
    await expect(open(params, total)).rejects.toThrow(`redirect ${to}`);
  });

  it('stays where the grants did not load', async () => {
    vi.mocked(fetchGrants).mockResolvedValue({ ok: false, status: 502, message: 'no' });
    const element = await GrantsPage({ searchParams: Promise.resolve({ page: '2' }) });
    expect((element.props as { initialError: string | null }).initialError).not.toBeNull();
  });

  it('stays on the first page without a grant', async () => {
    const element = await open({}, 0);
    expect((element.props as { total: number }).total).toBe(0);
  });
});
