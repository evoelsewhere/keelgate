import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from '@keelgate/server/api-error';

const agents = vi.hoisted(() => ({
  get: vi.fn(),
  post: vi.fn(),
  put: vi.fn(),
  delete: vi.fn(),
}));
const agentsGet = agents.get;
const identityGet = vi.hoisted(() => vi.fn());

vi.mock('@keelgate/server/client', async () => ({
  ApiError: (await import('@keelgate/server/api-error')).ApiError,
  keelgateClient: { get: identityGet },
}));
vi.mock('@keelgate/server/agents-client', () => ({ agentsClient: () => agents }));

import {
  cancelIntegrationSetup,
  deleteIntegration,
  exchangeGithubSetup,
  finishGithubSetup,
  finishProviderSetup,
  loadIntegration,
  loadIntegrationMembers,
  loadIntegrationSetups,
  loadIntegrations,
  replaceIntegrationCredentials,
  startGithubSetup,
  startProviderSetup,
  updateIntegration,
} from './integrations-server';

const GITHUB = { name: 'github-example-org', provider: 'github', display_name: 'example-org' };
const AUTH = { Authorization: 'Bearer token' };

beforeEach(() => vi.clearAllMocks());

describe('loadIntegrations', () => {
  it('returns the list with the linked-people counts', async () => {
    const counts = { members: 12, linked: { 'github-example-org': 8 } };
    agentsGet.mockResolvedValue({ integrations: [GITHUB], api_authoring: true });
    identityGet.mockResolvedValue(counts);

    expect(await loadIntegrations('token')).toEqual({
      integrations: [GITHUB],
      linkCounts: counts,
      apiAuthoring: true,
    });
    expect(agentsGet).toHaveBeenCalledWith('/api/v1/integrations');
    expect(identityGet).toHaveBeenCalledWith('/identity/integration-link-counts', AUTH);
  });

  it('returns the list without counts when identity refuses them', async () => {
    agentsGet.mockResolvedValue({ integrations: [GITHUB] });
    identityGet.mockRejectedValue(new ApiError(403, 'forbidden', 'forbidden'));

    expect(await loadIntegrations('token')).toEqual({
      integrations: [GITHUB],
      linkCounts: null,
      apiAuthoring: false,
    });
  });

  it('throws the refusal of the list itself', async () => {
    agentsGet.mockRejectedValue(new ApiError(403, 'forbidden', 'forbidden'));
    identityGet.mockResolvedValue({ members: 0, linked: {} });

    await expect(loadIntegrations('token')).rejects.toMatchObject({ status: 403 });
  });
});

describe('loadIntegration', () => {
  it('reads one integration by its encoded name', async () => {
    agentsGet.mockResolvedValue(GITHUB);

    expect(await loadIntegration('token', 'a/b')).toEqual(GITHUB);
    expect(agentsGet).toHaveBeenCalledWith('/api/v1/integrations/a%2Fb');
  });
});

describe('loadIntegrationMembers', () => {
  it.each([
    {
      query: { search: 'dana lee', state: 'linked' as const, page: 2 },
      path: '/identity/integrations/github-example-org/members?page=2&limit=50&search=dana+lee&state=linked',
    },
    {
      query: { search: '', state: '' as const, page: 1 },
      path: '/identity/integrations/github-example-org/members?page=1&limit=50',
    },
  ])('reads one page as $path', async ({ query, path }) => {
    const page = { members: [], total: 0, linked: 7, page: query.page, limit: 50 };
    identityGet.mockResolvedValue(page);

    expect(await loadIntegrationMembers('token', 'github-example-org', query)).toEqual(page);
    expect(identityGet).toHaveBeenCalledTimes(1);
    expect(identityGet).toHaveBeenCalledWith(path, AUTH);
  });
});

describe('the console writes', () => {
  it('call keelgate-agents with the routes and bodies of the API', async () => {
    agents.get.mockResolvedValue({ setups: [] });
    agents.post.mockResolvedValue({ status: 'waiting' });
    agents.put.mockResolvedValue(GITHUB);
    agents.delete.mockResolvedValue(undefined);

    await loadIntegrationSetups('token');
    await startGithubSetup('token', { name: 'github', organization: '' });
    await exchangeGithubSetup('token', { state: 's', code: 'c' });
    await finishGithubSetup('token', 'setup-1');
    await updateIntegration('token', 'github', { version: 1 });
    await replaceIntegrationCredentials('token', 'github', { version: 1 });
    await cancelIntegrationSetup('token', 'setup-1');
    await deleteIntegration('token', 'github');

    expect(agents.get).toHaveBeenCalledWith('/api/v1/integrations/setups');
    expect(agents.post.mock.calls).toEqual([
      ['/api/v1/integrations/github/setups', { name: 'github', organization: '' }],
      ['/api/v1/integrations/github/setups/exchange', { state: 's', code: 'c' }, 30_000],
      ['/api/v1/integrations/github/setups/setup-1/finish', {}, 30_000],
    ]);
    expect(agents.put.mock.calls).toEqual([
      ['/api/v1/integrations/github', { version: 1 }],
      ['/api/v1/integrations/github/credentials', { version: 1 }, 30_000],
    ]);
    expect(agents.delete.mock.calls).toEqual([
      ['/api/v1/integrations/setups/setup-1'],
      ['/api/v1/integrations/github'],
    ]);
  });

  it('refuse a name that would leave the route', async () => {
    await expect(deleteIntegration('token', '..')).rejects.toMatchObject({ status: 404 });
    await expect(finishGithubSetup('token', '.')).rejects.toMatchObject({ status: 404 });
    expect(agents.delete).not.toHaveBeenCalled();
    expect(agents.post).not.toHaveBeenCalled();
  });
});

describe('the setups of the providers with a form', () => {
  it('call keelgate-agents with the provider in the route', async () => {
    agents.post.mockResolvedValue({ id: 'setup-1' });

    await startProviderSetup('token', 'slack', { name: 'slack' });
    await finishProviderSetup('token', 'gitlab', 'setup-1', { group: 'acme' });

    expect(agents.post.mock.calls).toEqual([
      ['/api/v1/integrations/slack/setups', { name: 'slack' }],
      ['/api/v1/integrations/gitlab/setups/setup-1/finish', { group: 'acme' }, 30_000],
    ]);
  });

  it.each(['github', 'setups', '..', 'slack/x'])('refuse the provider %s', async (provider) => {
    await expect(startProviderSetup('token', provider, {})).rejects.toMatchObject({ status: 404 });
    await expect(finishProviderSetup('token', provider, 'setup-1', {})).rejects.toMatchObject({
      status: 404,
    });
    expect(agents.post).not.toHaveBeenCalled();
  });
});
