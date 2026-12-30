import { afterEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';

const nav = vi.hoisted(() => ({ search: '', push: vi.fn(), refresh: vi.fn() }));
vi.mock('next/navigation', () => ({
  useRouter: () => ({ push: nav.push, replace: vi.fn(), refresh: nav.refresh }),
  usePathname: () => '/agents/code-reviewer',
  useSearchParams: () => new URLSearchParams(nav.search),
}));

import type { WaitingOwner } from '@keelgate/shared/api';
import { StaticWaitingProposalsProvider } from '../../../_components/waiting-proposals';
import { WAITING_OWNERS, waitingOf } from '../../../memory/_components/memory-mock-data';
import { AgentDetailShell } from './agent-detail-shell';
import { CODE_REVIEWER } from '../../_components/agents-mock-data';
import { rowFor, runRowsFor } from './agent-detail-page-mock-data';
import { mockOverview } from './agent-overview-mock-data';
import { graderFleet } from './agent-grades-mock-data';

const agent = rowFor(CODE_REVIEWER);
const fleet = graderFleet();

/** Serves the agent's Graders and runs, recording each runs query. */
function serve() {
  const runQueries: URLSearchParams[] = [];
  server.use(
    http.get(`/api/agents/types/${agent.id}/graders`, () =>
      HttpResponse.json({ graders: fleet.list }),
    ),
    http.get(`/api/agents/types/${agent.id}/graders/:name`, ({ params }) =>
      HttpResponse.json(fleet.detail[String(params.name)]),
    ),
    http.get(`/api/agents/types/${agent.id}/runs`, ({ request }) => {
      runQueries.push(new URL(request.url).searchParams);
      return HttpResponse.json({ data: [], next_cursor: null });
    }),
    http.get('/api/agents/types/:id/effective-access', () => HttpResponse.json({ data: null })),
    http.get('/api/agents/types/overview/:slug', ({ params }) =>
      HttpResponse.json(mockOverview(String(params.slug), '7d')),
    ),
  );
  return runQueries;
}

const page = () => (
  <AgentDetailShell
    initialAgent={agent}
    initialRuns={runRowsFor(CODE_REVIEWER)}
    initialNextCursor={null}
    initialError={null}
    initialStatus="success"
    initialOverview={mockOverview(CODE_REVIEWER.slug, '7d')}
  />
);

describe('AgentDetailPage URL', () => {
  afterEach(() => vi.restoreAllMocks());

  it('opens the Grader the URL names, then follows a link to its failed runs', async () => {
    const runQueries = serve();
    nav.search = 'tab=grades&grader=summary-accurate';
    const { rerender } = renderWithProviders(page());
    expect(
      await screen.findByRole('heading', { name: fleet.detail['summary-accurate']!.description }),
    ).toBeInTheDocument();
    expect(runQueries).toHaveLength(0);

    nav.search = 'tab=runs&grader=summary-accurate&question=summary-correct&verdict=fail';
    rerender(page());
    await waitFor(() => expect(runQueries).toHaveLength(1));
    expect(runQueries[0]!.get('grader')).toBe('summary-accurate');
    expect(runQueries[0]!.get('question')).toBe('summary-correct');
    expect(runQueries[0]!.get('verdict')).toBe('fail');
    expect(
      await screen.findByText('Grader summary-accurate, question summary-correct, Fail'),
    ).toBeInTheDocument();

    // The same URL again does not read the runs again.
    rerender(page());
    expect(runQueries).toHaveLength(1);

    // A URL without the grade filter reads the runs again without it.
    nav.search = 'tab=runs';
    rerender(page());
    await waitFor(() => expect(runQueries).toHaveLength(2));
    expect(runQueries[1]!.has('grader')).toBe(false);
    expect(runQueries[1]!.has('question')).toBe(false);
    expect(runQueries[1]!.has('verdict')).toBe(false);
    expect(screen.queryByText(/^Grader summary-accurate/)).toBeNull();
  });

  it('pushes a history entry to open a Grader and replaces it to switch tabs', async () => {
    serve();
    // The page writes the query through the history API, which Next syncs into useSearchParams.
    const push = vi.spyOn(window.history, 'pushState').mockImplementation(() => undefined);
    const replace = vi.spyOn(window.history, 'replaceState').mockImplementation(() => undefined);
    nav.search = 'tab=grades';
    renderWithProviders(page());
    await userEvent.click(await screen.findByText('ci-read'));
    expect(push).toHaveBeenCalledWith(null, '', '/agents/code-reviewer?tab=grades&grader=ci-read');
    await userEvent.click(screen.getByRole('tab', { name: /Runs/ }));
    expect(replace).toHaveBeenCalledWith(null, '', '/agents/code-reviewer?tab=runs');
  });

  it('opens the chat page with this agent from Start run', async () => {
    serve();
    nav.search = '';
    nav.push.mockReset();
    renderWithProviders(page());
    await userEvent.click(screen.getByRole('button', { name: 'Start run' }));
    expect(nav.push).toHaveBeenCalledWith('/chat?agent=code-reviewer');
  });
});

describe('AgentDetailPage Memory tab', () => {
  it('counts the proposals of this agent for who may decide on them', () => {
    serve();
    nav.search = '';
    const under = (owners: WaitingOwner[]) => (
      <StaticWaitingProposalsProvider waiting={{ data: waitingOf(owners) }}>
        {page()}
      </StaticWaitingProposalsProvider>
    );
    const { rerender } = renderWithProviders(under(WAITING_OWNERS));
    expect(
      screen.getByRole('tab', { name: 'Memory 3 proposals wait for a decision' }),
    ).toHaveTextContent('Memory 3');
    rerender(under(WAITING_OWNERS.map((o) => ({ ...o, can_decide: false }))));
    expect(screen.getByRole('tab', { name: 'Memory' })).toBeInTheDocument();
    rerender(under(WAITING_OWNERS.filter((o) => o.agent_type_id !== CODE_REVIEWER.id)));
    expect(screen.getByRole('tab', { name: 'Memory' })).toBeInTheDocument();
  });
});

describe('AgentDetailPage load error', () => {
  it('asks the server for the page again and shows the agent it returns', async () => {
    serve();
    nav.search = '';
    nav.refresh.mockReset();
    const failed = (
      <AgentDetailShell
        initialAgent={null}
        initialRuns={[]}
        initialNextCursor={null}
        initialError="Request failed"
        initialStatus="error"
        initialOverview={null}
      />
    );
    const { rerender } = renderWithProviders(failed);
    expect(screen.getByRole('alert')).toHaveTextContent('Agent did not load');
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(nav.refresh).toHaveBeenCalled();

    rerender(page());
    expect(await screen.findByRole('heading', { name: agent.name })).toBeInTheDocument();
  });
});

describe('AgentDetailPage header', () => {
  afterEach(() => vi.restoreAllMocks());

  it('says who the agent is once, with a copy button for the slug', () => {
    serve();
    nav.search = '';
    renderWithProviders(page());
    expect(screen.getAllByRole('heading', { level: 1, name: agent.name })).toHaveLength(1);
    expect(screen.getAllByText(agent.modelId)).toHaveLength(1);
    expect(screen.getAllByText('Autonomous')).toHaveLength(1);
    expect(screen.getByRole('button', { name: 'Copy Slug' })).toBeInTheDocument();
  });

  it('keeps Start run disabled, and says why, while the agent is being provisioned', () => {
    serve();
    nav.search = '';
    renderWithProviders(
      <AgentDetailShell
        initialAgent={{ ...agent, state: 'provisioning', canRun: true }}
        initialRuns={[]}
        initialNextCursor={null}
        initialError={null}
        initialStatus="success"
      />,
    );
    const start = screen.getAllByRole('button', { name: 'Start run' })[0]!;
    expect(start).toBeDisabled();
    expect(start).toHaveAttribute('title', 'This agent is not ready');
  });

  it('says that an agent was not found, with a way back', () => {
    serve();
    nav.search = '';
    renderWithProviders(
      <AgentDetailShell
        initialAgent={null}
        initialRuns={[]}
        initialNextCursor={null}
        initialError={null}
        initialStatus="not_found"
      />,
    );
    expect(
      screen.getByText('It may have been deleted, or you may not have access.'),
    ).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Back to agents' })).toHaveAttribute('href', '/agents');
  });
});

describe('Configure with a connection that is gone', () => {
  const stored = { ...CODE_REVIEWER, connectors: [{ connection: 'jira', actions: ['read'] }] };

  async function openTools() {
    serve();
    nav.search = '';
    renderWithProviders(
      <AgentDetailShell
        initialAgent={rowFor(stored)}
        initialRuns={runRowsFor(stored)}
        initialNextCursor={null}
        initialError={null}
        initialStatus="success"
        initialOverview={mockOverview(stored.slug, '7d')}
      />,
    );
    await userEvent.click(await screen.findByRole('button', { name: 'Configure' }));
    const dialog = within(await screen.findByRole('dialog'));
    await userEvent.click(dialog.getByRole('button', { name: /^Tools & access/ }));
    return dialog;
  }

  it('says so, and its removal is an unsaved change', async () => {
    server.use(http.get('/api/agents/connectors', () => HttpResponse.json({ data: [] })));
    const dialog = await openTools();
    expect(await dialog.findByText('1 granted connection no longer exists.')).toBeInTheDocument();
    expect(dialog.queryByText(/unsaved change/)).toBeNull();
    await userEvent.click(dialog.getByRole('button', { name: 'Remove it' }));
    expect(dialog.queryByText(/no longer exists/)).toBeNull();
    expect(dialog.getByText('1 unsaved change')).toBeInTheDocument();
  });

  it('does not say so when the connections did not load, and keeps what is granted', async () => {
    server.use(
      http.get('/api/agents/connectors', () =>
        HttpResponse.json({ message: 'Could not load connections.' }, { status: 502 }),
      ),
    );
    const dialog = await openTools();
    expect(await dialog.findByText(/Connections failed to load/)).toBeInTheDocument();
    expect(dialog.queryByText(/no longer exists/)).toBeNull();
    expect(dialog.queryByText(/unsaved change/)).toBeNull();
  });
});
