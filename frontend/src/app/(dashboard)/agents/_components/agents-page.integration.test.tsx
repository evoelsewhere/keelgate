import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import { VIEWPORT, setViewportWidth } from '@keelgate/test-utils/viewport';
import { fmtUsd } from '@keelgate/utils';

const push = vi.hoisted(() => vi.fn());
vi.mock('next/navigation', () => ({
  useRouter: () => ({ push, replace: vi.fn(), refresh: vi.fn() }),
  usePathname: () => '/agents',
  useSearchParams: () => new URLSearchParams(),
}));

import { AgentsShell } from './agents-shell';
import { AGENT_ROWS, RUN_ROWS, mockRunArgs, mockRunStats } from './agents-mock-data';
import { mockInsightsResponse } from './agents-insights-mock-data';
import type { Period } from '../_lib/spend';

const VIEWER_SCOPES = ['agents:types:read', 'agents:environments:read', 'triggers:read'];
const CREATOR_SCOPES = [...VIEWER_SCOPES, 'agents:types:autonomous:write'];

type ShellProps = Parameters<typeof AgentsShell>[0];

function renderAgents(
  props: Partial<ShellProps> = {},
  { scopes = CREATOR_SCOPES, apiAuthoring = true } = {},
) {
  return renderWithProviders(
    <AgentsShell
      initialAgentTypes={AGENT_ROWS}
      {...mockRunArgs(RUN_ROWS)}
      initialError={null}
      initialInsights={mockInsightsResponse('7d')}
      {...props}
    />,
    { scopes, apiAuthoring },
  );
}

const spendOf = (slug: string, period: Period = '7d') =>
  mockInsightsResponse(period).usage.find((u) => u.agent_slug === slug)?.estimated_cost_usd ?? 0;

/** The agents' names in the order the table's rows show them. */
const rowNames = () =>
  screen
    .getAllByRole('row')
    .slice(1)
    .map((row) => AGENT_ROWS.find((a) => within(row).queryByText(a.name))?.name);

/** A figure's cell: its label, value and hint. */
const figure = (label: string) => {
  const strip = screen.getByLabelText('Agent figures');
  return within(strip).getByText(label).closest('[data-slot="metric"]') as HTMLElement;
};

const search = () => screen.getByPlaceholderText('Search agents…');

beforeEach(() => {
  push.mockReset();
  server.use(
    http.get('/api/agents/types/drafts', () => HttpResponse.json({ data: [] })),
    http.get('/api/agents/insights', ({ request }) => {
      const period = new URL(request.url).searchParams.get('period') as Period;
      return HttpResponse.json(mockInsightsResponse(period));
    }),
  );
});
afterEach(() => vi.restoreAllMocks());

describe('Agents page on a wide screen', () => {
  beforeEach(() => setViewportWidth(VIEWPORT.desktop));

  it('opens on the table, with running runs and spend for the chosen period', () => {
    renderAgents();
    expect(screen.getByRole('table')).toBeInTheDocument();
    expect(screen.getByRole('columnheader', { name: /Spend, 7d/ })).toBeInTheDocument();
    const agent = AGENT_ROWS[0]!;
    const row = screen.getByRole('row', { name: `Open ${agent.name}` });
    expect(row).toHaveTextContent(fmtUsd(spendOf(agent.slug)));
    expect(screen.queryByRole('columnheader', { name: /Created/ })).toBeNull();
  });

  it('sorts the agents by their spend', async () => {
    renderAgents();
    await userEvent.click(screen.getByRole('button', { name: /Spend, 7d/ }));
    const ascending = [...AGENT_ROWS].sort((a, b) => spendOf(a.slug) - spendOf(b.slug));
    expect(rowNames().map((n) => spendOf(AGENT_ROWS.find((a) => a.name === n)!.slug))).toEqual(
      ascending.map((a) => spendOf(a.slug)),
    );
  });

  it('drives the spend column and figure from the period control', async () => {
    renderAgents();
    expect(screen.getByText('Last 7 days')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: '30d' }));
    await waitFor(() => expect(screen.getByText('Last 30 days')).toBeInTheDocument());
    expect(screen.getByRole('columnheader', { name: /Spend, 30d/ })).toBeInTheDocument();
    await waitFor(() =>
      expect(figure('Spend')).toHaveTextContent(fmtUsd(mockInsightsResponse('30d').total_cost_usd)),
    );
  });

  it('keeps the search and the filter when the view changes', async () => {
    renderAgents();
    const [first, second] = AGENT_ROWS;
    await userEvent.type(search(), first!.name);
    await userEvent.click(screen.getByRole('button', { name: 'Card view' }));
    expect(screen.queryByRole('table')).toBeNull();
    expect(search()).toHaveValue(first!.name);
    expect(screen.getByRole('link', { name: first!.name })).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: second!.name })).toBeNull();

    await userEvent.clear(search());
    await userEvent.click(screen.getByRole('button', { name: /^Delegated/ }));
    await userEvent.click(screen.getByRole('button', { name: 'List view' }));
    const delegated = AGENT_ROWS.filter((a) => a.identityMode === 'delegated');
    expect(rowNames()).toHaveLength(delegated.length);
  });

  it('says when nothing matches in the card view, and clears both filters', async () => {
    renderAgents();
    await userEvent.click(screen.getByRole('button', { name: 'Card view' }));
    await userEvent.type(search(), 'no such agent');
    expect(screen.getByText('No agents match')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Clear filters' }));
    expect(search()).toHaveValue('');
    expect(screen.getByRole('link', { name: AGENT_ROWS[0]!.name })).toBeInTheDocument();
  });

  it('starts a run from a row and from its menu, and says why it cannot', async () => {
    renderAgents({ initialAgentTypes: AGENT_ROWS.map((a) => ({ ...a, canRun: true })) });
    const active = AGENT_ROWS.find((a) => a.state === 'active')!;
    const waiting = AGENT_ROWS.find((a) => a.state !== 'active')!;
    await userEvent.click(screen.getByRole('button', { name: `Start run for ${active.name}` }));
    expect(push).toHaveBeenLastCalledWith(`/chat?agent=${active.slug}`);
    expect(screen.getByRole('button', { name: `Start run for ${waiting.name}` })).toBeDisabled();

    push.mockReset();
    await userEvent.click(screen.getByRole('button', { name: `More actions for ${active.name}` }));
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Start run' }));
    expect(push).toHaveBeenCalledTimes(1);
    expect(push).toHaveBeenLastCalledWith(`/chat?agent=${active.slug}`);
  });
});

describe('Agents page figures', () => {
  it('counts the agents and the live runs, and links the running figure to Runs', () => {
    setViewportWidth(VIEWPORT.desktop);
    const stats = mockRunStats([]);
    stats.current = { ...stats.current, live: 50, longest_live_ms: 29 * 60_000 };
    renderAgents({ initialRunStats: stats });
    expect(figure('Agents')).toHaveTextContent(String(AGENT_ROWS.length));
    expect(figure('Running now')).toHaveTextContent('50');
    expect(figure('Running now')).toHaveTextContent('longest 29m');
    expect(screen.getByRole('link', { name: 'Open runs' })).toHaveAttribute(
      'href',
      '/runs?quick=active',
    );
  });

  it('says that nothing runs, with no link', () => {
    renderAgents({ initialRunStats: mockRunStats([]) });
    expect(figure('Running now')).toHaveTextContent('nothing running');
    expect(screen.queryByRole('link', { name: 'Open runs' })).toBeNull();
  });

  it('shows a dash for figures that cannot be read, and keeps the list', async () => {
    setViewportWidth(VIEWPORT.desktop);
    server.use(http.get('/api/agents/insights', () => new HttpResponse(null, { status: 503 })));
    renderAgents({ initialRunStats: null, initialInsights: null });
    expect(figure('Running now')).toHaveTextContent('–');
    await waitFor(() => expect(figure('Spend')).toHaveTextContent('unavailable'));
    expect(figure('Spend')).toHaveTextContent('–');
    const row = screen.getByRole('row', { name: `Open ${AGENT_ROWS[0]!.name}` });
    expect(within(row).getAllByText('–').length).toBeGreaterThan(0);
  });
});

describe('Agents page on a narrow screen', () => {
  it('shows a row per agent, with no view switch', async () => {
    setViewportWidth(VIEWPORT.phone);
    renderAgents();
    expect(screen.queryByRole('table')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Card view' })).toBeNull();
    const rows = () => screen.getAllByRole('button', { name: /^Open / });
    expect(rows()).toHaveLength(AGENT_ROWS.length);
    // The filter's "All" says how many there are.
    expect(screen.queryByText(`${AGENT_ROWS.length} agents`)).toBeNull();

    await userEvent.click(screen.getByRole('button', { name: /^Delegated/ }));
    const delegated = AGENT_ROWS.filter((a) => a.identityMode === 'delegated');
    expect(rows()).toHaveLength(delegated.length);

    await userEvent.click(screen.getByRole('button', { name: `Open ${delegated[0]!.name}` }));
    expect(push).toHaveBeenLastCalledWith(`/agents/${delegated[0]!.slug}`);
  });
});

describe('Agents page with nothing to show', () => {
  it('offers New agent once, with no figures, filters or spend', () => {
    renderAgents({ initialAgentTypes: [] });
    expect(screen.getByText('No agents yet')).toBeInTheDocument();
    expect(screen.getAllByRole('button', { name: /new agent/i })).toHaveLength(1);
    expect(screen.queryByLabelText('Agent figures')).toBeNull();
    expect(screen.queryByPlaceholderText('Search agents…')).toBeNull();
    expect(screen.queryByText(/^Spend,/)).toBeNull();
  });

  it('tells a viewer that no agent is shared with them', () => {
    renderAgents({ initialAgentTypes: [] }, { scopes: VIEWER_SCOPES });
    expect(screen.getByText('No agents are shared with you yet')).toBeInTheDocument();
    expect(screen.getByText('Ask an admin for access.')).toBeInTheDocument();
  });

  it('says that the agents did not load, and offers a retry', () => {
    renderAgents({ initialAgentTypes: [], initialError: 'The agents service is not reachable.' });
    expect(screen.getByRole('alert')).toHaveTextContent('Agents did not load');
    expect(screen.getByRole('alert')).toHaveTextContent('The agents service is not reachable.');
    expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument();
    expect(screen.queryByLabelText('Agent figures')).toBeNull();
  });
});

describe('Agents page permissions', () => {
  beforeEach(() => setViewportWidth(VIEWPORT.desktop));

  it('shows a viewer the agents with create and run controls disabled and explained', () => {
    renderAgents(
      { initialAgentTypes: AGENT_ROWS.map((a) => ({ ...a, canRun: false, canEdit: false })) },
      { scopes: VIEWER_SCOPES },
    );
    expect(screen.getByRole('button', { name: /new agent/i })).toBeDisabled();
    expect(screen.getByRole('button', { name: /new run/i })).toBeDisabled();
    for (const run of screen.getAllByRole('button', { name: /^Start run for/ })) {
      expect(run).toBeDisabled();
    }
    expect(
      screen.getByLabelText("You don't have permission to create agents."),
    ).toBeInTheDocument();
  });

  it('hides create in a locked tenant and keeps runs', () => {
    renderAgents(
      { initialAgentTypes: AGENT_ROWS.map((a) => ({ ...a, canRun: true })) },
      { apiAuthoring: false },
    );
    expect(screen.queryByRole('button', { name: /new agent/i })).not.toBeInTheDocument();
    expect(screen.getByText(/Agents in this tenant are managed in git/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /new run/i })).toBeEnabled();
  });

  it('marks a declared agent as managed in git', () => {
    renderAgents({ initialAgentTypes: AGENT_ROWS.map((a, i) => ({ ...a, declared: i === 0 })) });
    expect(screen.getAllByText('Managed in git')).toHaveLength(1);
  });
});

describe('Deleting a draft', () => {
  beforeEach(() => setViewportWidth(VIEWPORT.desktop));

  it('asks first, says why it failed, and leaves the list when it worked', async () => {
    let drafts = [
      { id: 'd1', payload: { name: 'Docs Writer' }, updated_at: '2026-10-25T00:00:00Z' },
    ];
    let answer = () =>
      HttpResponse.json({ code: 'x', message: 'The service is down' }, { status: 502 });
    const asked = vi.fn();
    server.use(
      http.get('/api/agents/types/drafts', () => HttpResponse.json({ data: drafts })),
      http.delete('/api/agents/types/drafts/d1', () => {
        asked();
        return answer();
      }),
    );
    renderAgents();
    await userEvent.click(await screen.findByRole('button', { name: /Drafts/ }));
    await userEvent.click(screen.getByRole('button', { name: 'Delete draft Docs Writer' }));
    expect(asked).not.toHaveBeenCalled();

    const dialog = within(screen.getByRole('dialog', { name: 'Delete draft' }));
    await userEvent.click(dialog.getByRole('button', { name: 'Delete draft' }));
    expect(await dialog.findByText('The service is down')).toBeInTheDocument();

    drafts = [];
    answer = () => HttpResponse.json({ data: { deleted: true } }) as never;
    await userEvent.click(dialog.getByRole('button', { name: 'Delete draft' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    await waitFor(() => expect(screen.queryByText('Docs Writer')).toBeNull());
  });
});
