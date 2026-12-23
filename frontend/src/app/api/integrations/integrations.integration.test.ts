/** Integration tests for the /api/integrations BFF routes over stubbed upstream reads. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { NextRequest } from 'next/server';
import { ApiError } from '@keelgate/server/api-error';

const mocks = vi.hoisted(() => ({
  loadIntegrations: vi.fn(),
  loadIntegration: vi.fn(),
  loadIntegrationMembers: vi.fn(),
  loadIntegrationSetups: vi.fn(),
  startGithubSetup: vi.fn(),
  exchangeGithubSetup: vi.fn(),
  finishGithubSetup: vi.fn(),
  cancelIntegrationSetup: vi.fn(),
  updateIntegration: vi.fn(),
  replaceIntegrationCredentials: vi.fn(),
  deleteIntegration: vi.fn(),
}));
vi.mock('@keelgate/server/session', () => ({
  getSession: vi.fn().mockResolvedValue({ accessToken: 'test-token' }),
  isSessionValid: vi.fn(),
}));
vi.mock('../../(dashboard)/integrations/_services/integrations-server', () => mocks);

import { isSessionValid } from '@keelgate/server/session';
import { GET as list } from './route';
import { DELETE as disconnect, GET as detail, PUT as update } from './[name]/route';
import { PUT as credentials } from './[name]/credentials/route';
import { GET as setups } from './setups/route';
import { DELETE as cancelSetup } from './setups/[id]/route';
import { POST as startSetup } from './github/setups/route';
import { POST as exchange } from './github/setups/exchange/route';
import { POST as finish } from './github/setups/[id]/finish/route';
import { GET as members } from './[name]/members/route';

const context = { params: Promise.resolve({ name: 'github-example-org' }) };
const request = (path: string) => new NextRequest(`http://localhost/api/integrations${path}`);
const send = (method: string, path: string, body?: string) =>
  new NextRequest(`http://localhost/api/integrations${path}`, {
    method,
    ...(body !== undefined && { body }),
  });
const byId = { params: Promise.resolve({ id: 'setup-1' }) };

beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(isSessionValid).mockReturnValue(true);
});

describe('/api/integrations routes', () => {
  it('refuse a caller with no session and read nothing', async () => {
    vi.mocked(isSessionValid).mockReturnValue(false);

    for (const res of [
      await list(request('')),
      await detail(request('/github-example-org'), context),
      await members(request('/github-example-org/members'), context),
    ]) {
      expect(res.status).toBe(401);
    }
    expect(mocks.loadIntegrations).not.toHaveBeenCalled();
    expect(mocks.loadIntegration).not.toHaveBeenCalled();
    expect(mocks.loadIntegrationMembers).not.toHaveBeenCalled();
  });

  it('return the list under data', async () => {
    const data = { integrations: [], linkCounts: null };
    mocks.loadIntegrations.mockResolvedValue(data);

    const res = await list(request(''));

    expect(await res.json()).toEqual({ data });
    expect(mocks.loadIntegrations).toHaveBeenCalledExactlyOnceWith('test-token');
  });

  it('pass an unknown integration through as 404 with its code', async () => {
    mocks.loadIntegration.mockRejectedValue(
      new ApiError(404, 'resource_not_found', 'integration not found'),
    );

    const res = await detail(request('/github-example-org'), context);

    expect(res.status).toBe(404);
    expect(await res.json()).toMatchObject({ code: 'resource_not_found' });
    expect(mocks.loadIntegration).toHaveBeenCalledWith('test-token', 'github-example-org');
  });

  it('forward one members page with its search, state and page', async () => {
    const page = { members: [], total: 0, linked: 0, page: 3, limit: 50 };
    mocks.loadIntegrationMembers.mockResolvedValue(page);

    const res = await members(
      request('/github-example-org/members?search=dana&state=linked&page=3'),
      context,
    );

    expect(await res.json()).toEqual({ data: page });
    expect(mocks.loadIntegrationMembers).toHaveBeenCalledExactlyOnceWith(
      'test-token',
      'github-example-org',
      { search: 'dana', state: 'linked', page: 3 },
    );
  });

  it('read everyone on page 1 for a state and a page it does not know', async () => {
    mocks.loadIntegrationMembers.mockResolvedValue({ members: [], total: 0, linked: 0 });

    for (const query of ['?state=everyone&page=x', '?page=0', '?page=-4', '']) {
      await members(request(`/github-example-org/members${query}`), context);
      expect(mocks.loadIntegrationMembers).toHaveBeenLastCalledWith(
        'test-token',
        'github-example-org',
        { search: '', state: '', page: 1 },
      );
    }
  });
});

describe('/api/integrations console writes', () => {
  const calls = () => [
    setups(request('/setups')),
    startSetup(send('POST', '/github/setups', '{}')),
    exchange(send('POST', '/github/setups/exchange', '{}')),
    finish(send('POST', '/github/setups/setup-1/finish'), byId),
    cancelSetup(send('DELETE', '/setups/setup-1'), byId),
    update(send('PUT', '/github', '{}'), context),
    credentials(send('PUT', '/github/credentials', '{}'), context),
    disconnect(send('DELETE', '/github'), context),
  ];

  it('refuse a caller with no session and write nothing', async () => {
    vi.mocked(isSessionValid).mockReturnValue(false);

    for (const res of await Promise.all(calls())) expect(res.status).toBe(401);
    for (const mock of Object.values(mocks)) expect(mock).not.toHaveBeenCalled();
  });

  it('start a setup, exchange its code and finish it', async () => {
    mocks.startGithubSetup.mockResolvedValue({ id: 'setup-1' });
    mocks.exchangeGithubSetup.mockResolvedValue({ install_url: 'https://github.com/x' });
    mocks.finishGithubSetup.mockResolvedValue({ status: 'waiting' });

    const started = await startSetup(
      send('POST', '/github/setups', '{"name":"github","organization":"acme"}'),
    );
    expect(started.status).toBe(201);
    expect(await started.json()).toEqual({ data: { id: 'setup-1' } });
    expect(mocks.startGithubSetup).toHaveBeenCalledWith('test-token', {
      name: 'github',
      organization: 'acme',
    });

    await exchange(send('POST', '/github/setups/exchange', '{"state":"s","code":"c"}'));
    expect(mocks.exchangeGithubSetup).toHaveBeenCalledWith('test-token', { state: 's', code: 'c' });

    const finished = await finish(send('POST', '/github/setups/setup-1/finish'), byId);
    expect(await finished.json()).toEqual({ data: { status: 'waiting' } });
    expect(mocks.finishGithubSetup).toHaveBeenCalledWith('test-token', 'setup-1');
  });

  it('answer 204 to a cancel and a disconnect', async () => {
    expect((await cancelSetup(send('DELETE', '/setups/setup-1'), byId)).status).toBe(204);
    expect((await disconnect(send('DELETE', '/github'), context)).status).toBe(204);
    expect(mocks.cancelIntegrationSetup).toHaveBeenCalledWith('test-token', 'setup-1');
    expect(mocks.deleteIntegration).toHaveBeenCalledWith('test-token', 'github-example-org');
  });

  it('pass a refusal through with its code and no part of the body', async () => {
    mocks.replaceIntegrationCredentials.mockRejectedValue(
      new ApiError(400, 'validation_failed', 'this private key belongs to another App'),
    );

    const res = await credentials(
      send('PUT', '/github/credentials', '{"version":1,"private_key":"marker-key"}'),
      context,
    );

    expect(res.status).toBe(400);
    const text = await res.text();
    expect(text).toContain('belongs to another App');
    expect(text).not.toContain('marker-key');
  });

  it('refuse a body that is not a JSON object', async () => {
    for (const res of [
      await startSetup(send('POST', '/github/setups', '[]')),
      await update(send('PUT', '/github', 'x'), context),
      await credentials(send('PUT', '/github/credentials', ''), context),
    ]) {
      expect(res.status).toBe(400);
    }
    expect(mocks.startGithubSetup).not.toHaveBeenCalled();
    expect(mocks.updateIntegration).not.toHaveBeenCalled();
    expect(mocks.replaceIntegrationCredentials).not.toHaveBeenCalled();
  });
});
