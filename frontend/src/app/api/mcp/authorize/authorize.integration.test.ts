/** Integration tests for the refusal of an MCP consent request: where the route sends the person. */
import { beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('@keelgate/server/config', () => ({ config: { keelgateApiUrl: 'http://api.test' } }));
vi.mock('@keelgate/server/session', () => ({
  getSession: vi.fn().mockResolvedValue({ accessToken: 'test-token' }),
  isSessionValid: vi.fn(),
}));
vi.mock('@keelgate/server/mcp-redirect', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@keelgate/server/mcp-redirect')>()),
  isRegisteredRedirect: vi.fn(),
}));

import { isSessionValid } from '@keelgate/server/session';
import { isRegisteredRedirect } from '@keelgate/server/mcp-redirect';
import { POST } from './route';

const LOOPBACK = 'http://127.0.0.1:9876/callback';
const HOSTED = 'https://app.example.com/callback';

function refuse(redirectUri: string) {
  const query = new URLSearchParams({
    client_id: 'cli',
    redirect_uri: redirectUri,
    code_challenge: 'challenge',
    code_challenge_method: 'S256',
    state: 'abc',
  });
  return POST(
    new Request(`http://localhost/api/mcp/authorize?${query.toString()}`, {
      method: 'POST',
      body: new URLSearchParams({ decision: 'deny', csrf_token: 'csrf' }),
    }),
  );
}

beforeEach(() => {
  vi.mocked(isSessionValid).mockReturnValue(true);
  vi.mocked(isRegisteredRedirect).mockResolvedValue(false);
});

describe('a refused MCP consent request', () => {
  it('goes back to a client on this computer with access_denied and its state', async () => {
    const res = await refuse(LOOPBACK);
    expect(await res.json()).toEqual({ redirect: `${LOOPBACK}?error=access_denied&state=abc` });
  });

  it('goes to an address on the web only when the client registered it', async () => {
    const refused = await refuse(HOSTED);
    expect(refused.status).toBe(400);
    expect(await refused.json()).toEqual({ error: 'invalid_request' });

    vi.mocked(isRegisteredRedirect).mockResolvedValue(true);
    const res = await refuse(HOSTED);
    expect(await res.json()).toEqual({ redirect: `${HOSTED}?error=access_denied&state=abc` });
    expect(isRegisteredRedirect).toHaveBeenLastCalledWith('cli', HOSTED, 'test-token');
  });

  it('gives no address on the web to a person whose session ended', async () => {
    vi.mocked(isSessionValid).mockReturnValue(false);
    const res = await refuse(HOSTED);
    expect(res.status).toBe(401);
    expect(await res.json()).toEqual({ error: 'session_expired' });
  });
});
