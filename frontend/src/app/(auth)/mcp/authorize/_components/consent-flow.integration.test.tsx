/**
 * Integration tests for the tenant row on the MCP consent page: the Switch control shows only with
 * two or more tenants, and a switch returns to this consent request.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import type { TenantOption } from '@keelgate/server/auth-config';
import { ConsentFlow, type ConsentFlowProps } from './consent-flow';

vi.mock('@keelgate/lib/tenant-switch', () => ({
  startTenantSwitch: vi.fn(),
  onTenantSwitch: () => () => {},
}));

import { startTenantSwitch } from '@keelgate/lib/tenant-switch';

const PLATFORM: TenantOption = {
  id: 'keelgate-tenant-example',
  displayName: 'Example Platform',
  active: true,
};
const DATA: TenantOption = {
  id: 'keelgate-tenant-example-data',
  displayName: 'Example Data',
  active: false,
};
const CONSENT_PATH = '/mcp/authorize?client_id=cli&state=abc';

function renderConsent(tenants: TenantOption[]) {
  const props: ConsentFlowProps = {
    clientName: 'Claude Code',
    userEmail: 'dev@example.com',
    tenantName: 'Example Platform',
    tenants,
    consentPath: CONSENT_PATH,
    server: null,
    domains: [],
    techRows: [],
    externalRedirect: null,
    actionUrl: '/api/mcp/authorize',
    csrfToken: 'csrf',
  };
  return renderWithProviders(<ConsentFlow {...props} />);
}

describe('ConsentFlow tenant row', () => {
  it('shows the tenant name and no Switch control with one tenant', () => {
    renderConsent([PLATFORM]);
    expect(screen.getByText('Example Platform')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Switch tenant/ })).not.toBeInTheDocument();
  });

  it('switches tenant and returns to this consent request with two tenants', async () => {
    vi.mocked(startTenantSwitch).mockResolvedValue();
    const user = userEvent.setup();
    renderConsent([PLATFORM, DATA]);

    await user.click(screen.getByRole('button', { name: 'Switch tenant from Example Platform' }));
    await user.click(await screen.findByRole('button', { name: 'Example Data' }));

    expect(startTenantSwitch).toHaveBeenCalledWith({
      email: 'dev@example.com',
      tenantId: 'keelgate-tenant-example-data',
      returnPath: CONSENT_PATH,
    });
  });
});

const AGENTS = {
  name: 'agents',
  scope: 'mcp:keelgate:agents:use',
  tools: [
    {
      name: 'agents.list',
      description: 'List agents',
      scope: 'mcp:keelgate:agents.list:use',
      granted: true,
    },
    { name: 'agents.run', description: '', scope: 'mcp:keelgate:agents.run:use', granted: false },
  ],
};

function renderServer(extra: Partial<ConsentFlowProps> = {}) {
  const props: ConsentFlowProps = {
    clientName: 'Claude Code',
    userEmail: 'dev@example.com',
    tenantName: 'Example Platform',
    tenants: [PLATFORM],
    consentPath: CONSENT_PATH,
    server: { name: 'keelgate', displayName: 'keelgate', endpoint: 'https://api.example.com/mcp' },
    domains: [AGENTS],
    techRows: [{ label: 'Client ID', value: 'example-client' }],
    externalRedirect: null,
    actionUrl: '/api/mcp/authorize',
    csrfToken: 'csrf',
    ...extra,
  };
  return renderWithProviders(<ConsentFlow {...props} />);
}

describe('ConsentFlow decision', () => {
  it('says who asks, as whom, what it can do and for how long', () => {
    renderServer();
    expect(
      screen.getByRole('heading', { name: 'Claude Code wants to use your tools' }),
    ).toBeTruthy();
    expect(screen.getByText('It will act as you on the keelgate server.')).toBeTruthy();
    expect(screen.getByText('dev@example.com')).toBeTruthy();
    expect(screen.getByText('agents.list')).toBeTruthy();
    expect(screen.getByText('List agents')).toBeTruthy();
    for (const label of ['Acting as', 'Can use', 'Access lasts']) {
      expect(screen.getByText(label)).toBeTruthy();
    }
    expect(screen.getByText('Until it expires. Then it asks you again.')).toBeTruthy();
  });

  it('lists only the tools the person holds, and says how many more there are', async () => {
    const user = userEvent.setup();
    renderServer();
    expect(screen.queryByText('agents.run')).toBeNull();
    expect(screen.getByText('1 more tool is not available to you')).toBeTruthy();
    await user.click(screen.getByRole('button', { name: 'Show the tool that is not available' }));
    expect(screen.getByText('agents.run')).toBeTruthy();
  });

  it('says a client would get no tool, and does not push Allow access', () => {
    renderServer({
      domains: [{ ...AGENTS, tools: AGENTS.tools.map((t) => ({ ...t, granted: false })) }],
    });
    expect(
      screen.getByText('No tool. You have none on this server, so Claude Code would get none.'),
    ).toBeTruthy();
    const allow = screen.getByRole('button', { name: 'Allow access' });
    expect(allow.className).not.toContain('bg-accent ');
  });

  it('folds a group after six tools', async () => {
    const user = userEvent.setup();
    const tools = Array.from({ length: 9 }, (_, i) => ({
      name: `agents.tool${i}`,
      description: `Tool number ${i}`,
      scope: `s${i}`,
      granted: true,
    }));
    renderServer({ domains: [{ ...AGENTS, tools }] });
    expect(screen.queryByText('Tool number 6')).toBeNull();
    await user.click(screen.getByRole('button', { name: 'Show 3 more' }));
    expect(screen.getByText('Tool number 8')).toBeTruthy();
  });

  it('shows where the access goes when that is not this computer', () => {
    renderServer({ externalRedirect: 'https://app.example.com/callback' });
    expect(screen.getByText('https://app.example.com/callback')).toBeTruthy();
  });

  it('keeps the technical values in Request details', async () => {
    const user = userEvent.setup();
    renderServer();
    expect(screen.queryByText('example-client')).toBeNull();
    await user.click(screen.getByRole('button', { name: 'Request details' }));
    expect(screen.getByText('example-client')).toBeTruthy();
    expect(screen.getByText('mcp:keelgate:agents.list:use')).toBeTruthy();
  });

  it('shows a tool by its name, with the first sentence of its description', async () => {
    const user = userEvent.setup();
    const tool = (name: string, description: string, granted = true) => ({
      name,
      description,
      scope: `s:${name}`,
      granted,
    });
    renderServer({
      domains: [
        {
          ...AGENTS,
          tools: [
            tool('runs.get', 'Get a run by id, e.g. To poll it. Each run carries its usage.'),
            tool('runs.list', 'List runs,\nnewest first\n\nPaginated.'),
            tool('runs.start', 'Start a run of v1.2 of an agent'),
            tool('runs.stop', 'Stop a run. It cannot be resumed.', false),
          ],
        },
      ],
    });
    expect(screen.getByText('runs.get')).toBeTruthy();
    expect(screen.getByText('Get a run by id, e.g. To poll it.')).toBeTruthy();
    expect(screen.queryByText(/Each run carries/)).toBeNull();
    expect(screen.getByText('List runs, newest first')).toBeTruthy();
    expect(screen.getByText('Start a run of v1.2 of an agent')).toBeTruthy();
    await user.click(screen.getByRole('button', { name: 'Show the tool that is not available' }));
    expect(screen.getByText('runs.stop')).toBeTruthy();
    expect(screen.getByText('Stop a run.')).toBeTruthy();
  });

  it('shows markup in a client name or a description as plain text', () => {
    const client = '<b>Bold</b> client';
    const about = '<img src=x onerror=alert(1)> reads <a href="https://example.com">this</a>';
    const { container } = renderServer({
      clientName: client,
      domains: [
        { ...AGENTS, tools: [{ name: 'a.b', description: about, scope: 's', granted: true }] },
      ],
    });
    expect(screen.getByRole('heading', { name: `${client} wants to use your tools` })).toBeTruthy();
    expect(screen.getByText(about)).toBeTruthy();
    // The logo is an image too, so the elements the markup would have made are named exactly.
    expect(container.querySelector('img[src="x"], b, a[href="https://example.com"]')).toBeNull();
  });
});

describe('ConsentFlow Cancel', () => {
  /** What the route answers a refusal with: the client's address, which only the route builds. */
  const REFUSED = 'http://127.0.0.1:9876/callback?error=access_denied&state=abc';
  const cancel = () => userEvent.click(screen.getByRole('button', { name: 'Cancel' }));

  beforeEach(() => {
    vi.stubGlobal('location', { ...window.location, href: 'http://localhost:3000/mcp/authorize' });
  });
  afterEach(() => vi.unstubAllGlobals());

  it('sends the refusal, and goes where the route says', async () => {
    let sent: { address: string; form: string } | null = null;
    server.use(
      http.post('*/api/mcp/authorize', async ({ request }) => {
        sent = { address: new URL(request.url).search, form: await request.text() };
        return HttpResponse.json({ redirect: REFUSED });
      }),
    );
    renderServer({ actionUrl: '/api/mcp/authorize?client_id=cli&state=abc' });
    await cancel();
    expect(await screen.findByRole('heading', { name: 'Request cancelled' })).toBeTruthy();
    expect(sent).toEqual({
      address: '?client_id=cli&state=abc',
      form: 'decision=deny&csrf_token=csrf',
    });
    await waitFor(() => expect(window.location.href).toBe(REFUSED), { timeout: 3000 });
  });

  it('offers no way back to a request that has its answer, and a way on', async () => {
    server.use(http.post('*/api/mcp/authorize', () => HttpResponse.json({ redirect: REFUSED })));
    renderServer();
    await cancel();
    const goOn = await screen.findByRole('button', { name: 'Continue' });
    expect(screen.queryByRole('button', { name: 'Back to request' })).toBeNull();
    await userEvent.click(goOn);
    expect(window.location.href).toBe(REFUSED);
  });

  it('does not say that it is cancelled before the route has answered', async () => {
    server.use(http.post('*/api/mcp/authorize', () => new Promise(() => {})));
    renderServer();
    await cancel();
    expect(screen.getByRole('status', { name: 'Cancelling' })).toBeTruthy();
    expect(screen.queryByRole('heading', { name: 'Request cancelled' })).toBeNull();
  });

  it('does not wait for ever for a route that never answers', async () => {
    const given = new AbortController();
    const timeout = vi.spyOn(AbortSignal, 'timeout').mockReturnValue(given.signal);
    server.use(http.post('*/api/mcp/authorize', () => new Promise(() => {})));
    renderServer();
    await cancel();
    expect(timeout).toHaveBeenCalledWith(15_000);
    given.abort();
    expect(await screen.findByRole('alert')).toHaveTextContent('was not told that you cancelled');
    timeout.mockRestore();
  });

  it.each([
    ['refuses', () => HttpResponse.json({ error: 'server_error' }, { status: 502 })],
    ['answers without an address', () => HttpResponse.json({})],
    ['cannot be reached', () => HttpResponse.error()],
  ])('says that the client was not told when the route %s', async (_, answer) => {
    server.use(http.post('*/api/mcp/authorize', answer));
    renderServer();
    await cancel();
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Claude Code was not told that you cancelled, and got no access.',
    );
    expect(screen.queryByRole('heading', { name: 'Request cancelled' })).toBeNull();
    expect(window.location.href).toBe('http://localhost:3000/mcp/authorize');

    // The person can try again, and the second try says what it did.
    server.use(http.post('*/api/mcp/authorize', () => HttpResponse.json({ redirect: REFUSED })));
    await cancel();
    expect(await screen.findByRole('heading', { name: 'Request cancelled' })).toBeTruthy();
  });
});

describe('ConsentFlow without a session', () => {
  const REFUSED = 'http://127.0.0.1:9876/callback?error=access_denied&state=abc';
  const answer = (body: object, status = 401) =>
    server.use(http.post('*/api/mcp/authorize', () => HttpResponse.json(body, { status })));
  const press = (name: string) => userEvent.click(screen.getByRole('button', { name }));

  beforeEach(() => {
    vi.stubGlobal('location', { ...window.location, href: 'http://localhost:3000/mcp/authorize' });
  });
  afterEach(() => vi.unstubAllGlobals());

  it('says that a client got its code only when the route gave one', async () => {
    answer({ redirect: 'http://127.0.0.1:9876/callback?code=c&state=abc' }, 200);
    renderServer();
    await press('Allow access');
    expect(await screen.findByRole('heading', { name: 'Claude Code is connected' })).toBeTruthy();
  });

  it('says that the session ended and how to go on, and tells the client', async () => {
    answer({ error: 'session_expired', redirect: REFUSED });
    renderServer();
    await press('Allow access');
    expect(await screen.findByRole('heading', { name: 'Your session ended' })).toBeTruthy();
    expect(
      screen.getByText(/^Claude Code got no access\. .*start again from Claude Code/),
    ).toBeTruthy();
    expect(screen.queryByText(/is connected/)).toBeNull();
    await press('Continue');
    expect(window.location.href).toBe(REFUSED);
  });

  it('tells the client also when the person does nothing', async () => {
    const timer = vi.spyOn(window, 'setTimeout');
    answer({ error: 'session_expired', redirect: REFUSED });
    renderServer();
    await press('Allow access');
    await screen.findByRole('heading', { name: 'Your session ended' });
    const goOn = timer.mock.calls.find(([, ms]) => ms === 10_000)?.[0] as () => void;
    timer.mockRestore();
    goOn();
    expect(window.location.href).toBe(REFUSED);
  });

  it.each(['Allow access', 'Cancel'])(
    'leads back to the request through sign-in when the client cannot be told (%s)',
    async (button) => {
      answer({ error: 'session_expired' });
      renderServer();
      await press(button);
      expect(await screen.findByRole('heading', { name: 'Your session ended' })).toBeTruthy();
      await press('Sign in again');
      expect(window.location.href).toBe(CONSENT_PATH);
    },
  );
});
