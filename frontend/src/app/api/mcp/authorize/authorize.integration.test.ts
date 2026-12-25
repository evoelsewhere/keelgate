/** Integration tests for the decision on an MCP consent request: where the route sends the person. */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('@keelgate/server/config', () => ({ config: { keelgateApiUrl: 'http://api.test' } }));
vi.mock('@keelgate/server/session', () => ({
  getSession: vi.fn().mockResolvedValue({
    accessToken: 'test-token',
    tenantId: 'keelgate-tenant-example',
    user: { email: 'dev@example.com' },
  }),
  isSessionValid: vi.fn(),
}));
vi.mock('@keelgate/server/mcp-redirect', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@keelgate/server/mcp-redirect')>()),
  isRegisteredRedirect: vi.fn(),
}));
vi.mock('@keelgate/server/mcp-consent', () => ({ consentTokenValid: () => true }));

import { isSessionValid } from '@keelgate/server/session';
import { isRegisteredRedirect } from '@keelgate/server/mcp-redirect';
import { POST } from './route';

const LOOPBACK = 'http://127.0.0.1:9876/callback';
const HOSTED = 'https://app.example.com/callback';

function decide(decision: 'approve' | 'deny', redirectUri: string) {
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
      body: new URLSearchParams({ decision, csrf_token: 'csrf' }),
    }),
  );
}
const refuse = (redirectUri: string) => decide('deny', redirectUri);
const approve = (redirectUri: string) => decide('approve', redirectUri);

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

describe('an approved MCP consent request', () => {
  /** What the identity service answers when it is asked for a code. */
  const identity = (status: number, body: unknown) =>
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(Response.json(body, { status })));
  afterEach(() => vi.unstubAllGlobals());

  it('goes back with the code', async () => {
    identity(200, { code: 'example-code' });
    const res = await approve(LOOPBACK);
    expect(res.status).toBe(200);
    expect(await res.json()).toEqual({ redirect: `${LOOPBACK}?code=example-code&state=abc` });
  });

  it('is no success when the session ended, and still has the refusal for the client', async () => {
    vi.mocked(isSessionValid).mockReturnValue(false);
    const res = await approve(LOOPBACK);
    expect(res.status).toBe(401);
    expect(await res.json()).toEqual({
      error: 'session_expired',
      redirect: `${LOOPBACK}?error=access_denied&state=abc`,
    });
  });

  it('says that the session ended when the identity service no longer takes it', async () => {
    identity(401, { code: 'unauthorized' });
    const res = await approve(LOOPBACK);
    expect(res.status).toBe(401);
    expect(await res.json()).toEqual({
      error: 'session_expired',
      redirect: `${LOOPBACK}?error=access_denied&state=abc`,
    });
  });

  it('gives no address on the web to a person whose session ended', async () => {
    vi.mocked(isSessionValid).mockReturnValue(false);
    const res = await approve(HOSTED);
    expect(res.status).toBe(401);
    expect(await res.json()).toEqual({ error: 'session_expired' });
  });
});
