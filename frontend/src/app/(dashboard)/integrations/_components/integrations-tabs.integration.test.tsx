/** Integration tests for the lists that share the Integrations address, and their scopes. */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import { MOCK_CONNECTIONS } from '../../connections/_components/connections-mock-data';
import { MOCK_SERVERS } from '../../mcp-gateway/_components/mcp-mock-data';
import { IntegrationsTabs } from './integrations-tabs';
import { DEFAULT_INTEGRATIONS, listOf } from './integrations-mock-data';

// The search params as Next keeps them: a history replace updates them, as Next's patch does.
const nav = vi.hoisted(() => ({ search: '', listeners: new Set<() => void>() }));
vi.mock('next/navigation', async () => {
  const { useSyncExternalStore } = await import('react');
  const subscribe = (listener: () => void) => {
    nav.listeners.add(listener);
    return () => nav.listeners.delete(listener);
  };
  return {
    useRouter: () => ({ push: vi.fn() }),
    useSearchParams: () => new URLSearchParams(useSyncExternalStore(subscribe, () => nav.search)),
  };
});

/** What the top bar does: the address changes, and the page stays. */
function go(search: string) {
  act(() => {
    nav.search = search;
    nav.listeners.forEach((listener) => listener());
  });
}

beforeEach(() => {
  nav.search = '';
  server.use(
    http.get('/api/integrations', () => HttpResponse.json({ data: listOf(DEFAULT_INTEGRATIONS) })),
  );
});

afterEach(() => {
  vi.restoreAllMocks();
});

// An awaited act lets the streamed tabs resolve their data.
async function renderPage(scopes = ['platform:read']) {
  await act(async () => {
    renderWithProviders(
      <IntegrationsTabs
        connections={Promise.resolve({ rows: MOCK_CONNECTIONS, error: null, usedByError: null })}
        mcpServers={Promise.resolve({ servers: MOCK_SERVERS, error: null })}
      />,
      { scopes },
    );
  });
}

const title = () => screen.getByRole('heading', { level: 1 }).textContent;

describe('IntegrationsTabs', () => {
  it('opens on Integrations with no tab in the URL', async () => {
    await renderPage();
    expect(screen.getByRole('heading', { name: 'Integrations' })).toBeVisible();
    expect(
      screen.getByText('GitHub, Slack and the other systems your agents work with.'),
    ).toBeVisible();
    expect(await screen.findByRole('button', { name: /^Needs attention/ })).toBeVisible();
  });

  it.each([
    ['connections', 'Connections', 'github-example-org'],
    ['mcp-servers', 'MCP servers', 'keelgate Platform'],
  ])('opens on the tab in ?tab=%s with its streamed rows', async (param, name, row) => {
    nav.search = `tab=${param}`;
    await renderPage();
    expect(title()).toBe(name);
    expect(await screen.findByText(row)).toBeVisible();
  });

  it('keeps a search on one tab across a visit to another', async () => {
    nav.search = 'tab=mcp-servers';
    await renderPage();
    const search = screen.getByPlaceholderText('Search servers…');
    await userEvent.type(search, 'linear');

    go('');
    expect(title()).toBe('Integrations');
    expect(search).not.toBeVisible();
    go('tab=mcp-servers');
    expect(search).toBeVisible();
    expect(search).toHaveValue('linear');
  });

  it.each([
    [true, 'a table'],
    [false, 'cards'],
  ])('lists the connections on a desktop screen: %s, as %s', async (desktop) => {
    const matchMedia = vi.spyOn(window, 'matchMedia').mockImplementation(
      (query) =>
        ({
          matches: desktop,
          media: query,
          addEventListener() {},
          removeEventListener() {},
        }) as unknown as MediaQueryList,
    );
    nav.search = 'tab=connections';
    await renderPage();
    expect(await screen.findByText('billing-api')).toBeVisible();
    // By role, only what shows counts: the other lists are there and hidden.
    if (desktop) expect(screen.getByRole('table')).toBeVisible();
    else expect(screen.queryByRole('table')).toBeNull();
    expect(screen.getByLabelText('View details for billing-api')).toBeVisible();
    matchMedia.mockRestore();
  });

  it('opens a connection named in ?connection= on the Connections tab', async () => {
    nav.search = 'tab=connections&connection=billing-api';
    await renderPage();
    expect(await screen.findByRole('dialog', { name: 'billing-api' })).toBeVisible();
  });

  it('opens no connection named in ?connection= on another tab', async () => {
    nav.search = 'tab=mcp-servers&connection=billing-api';
    await renderPage();
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('opens the linked connection when the Connections tab is chosen later', async () => {
    nav.search = 'tab=mcp-servers&connection=billing-api';
    await renderPage();

    go('tab=connections&connection=billing-api');
    expect(await screen.findByRole('dialog', { name: 'billing-api' })).toBeVisible();
  });

  it('marks the connection an Integration owns with a link to it', async () => {
    nav.search = 'tab=connections';
    await renderPage();
    const marks = screen.getAllByRole('link', { name: /^Open .*example-org$/ });
    expect(marks).toHaveLength(1);
    expect(marks[0]).toHaveAttribute('href', '/integrations/github-example-org');
  });

  it('shows no list before the session loads', async () => {
    // No permissions provider: the session never loads.
    await act(async () => {
      render(
        <IntegrationsTabs
          connections={Promise.resolve({ rows: [], error: null, usedByError: null })}
          mcpServers={Promise.resolve({ servers: [], error: null })}
        />,
      );
    });
    expect(document.querySelector('[aria-busy=true]')).not.toBeNull();
    expect(screen.queryByPlaceholderText('Search servers…')).toBeNull();
  });

  it.each([
    [['platform:integrations:read'], 'Integrations'],
    [[], 'MCP servers'],
  ])('shows a reader with scopes %j, who may not read connections, %s', async (scopes, shown) => {
    nav.search = 'tab=connections';
    await renderPage(scopes);
    expect(title()).toBe(shown);
  });
});
