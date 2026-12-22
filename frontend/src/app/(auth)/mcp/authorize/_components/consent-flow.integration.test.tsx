/**
 * Integration tests for the tenant row on the MCP consent page: the Switch control shows only with
 * two or more tenants, and a switch returns to this consent request.
 */
import { describe, expect, it, vi } from 'vitest';
import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '@keelgate/test-utils';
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

  it('refuses the client on Cancel without asking for a code', async () => {
    const user = userEvent.setup();
    renderServer();
    await user.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(screen.getByRole('heading', { name: 'Request cancelled' })).toBeTruthy();
  });
});
