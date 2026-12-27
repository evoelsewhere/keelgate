import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { renderWithProviders } from '@keelgate/test-utils';
import { VIEWPORT, setViewportWidth } from '@keelgate/test-utils/viewport';
import type { RunWithAttribution } from '@keelgate/shared/api';
import type { RunsFeed } from '../_hooks/use-runs-feed';
import type { RunCounts } from '../_hooks/use-run-counts';

const nav = vi.hoisted(() => ({ search: '' }));
vi.mock('next/navigation', () => ({
  usePathname: () => '/runs',
  useSearchParams: () => new URLSearchParams(nav.search),
}));
vi.mock('../../agents/_services/agents-api', () => ({
  fetchAgentTypes: () => Promise.resolve({ data: [], error: null }),
}));
const feed = vi.hoisted(() => ({ current: {} as RunsFeed }));
vi.mock('../_hooks/use-runs-feed', () => ({ useRunsFeed: () => feed.current }));
const counts = vi.hoisted(() => ({ current: {} as RunCounts }));
vi.mock('../_hooks/use-run-counts', () => ({ useRunCounts: () => counts.current }));
const openPage = vi.hoisted(() => ({ runs: [] as unknown[], query: '' }));
const queue = vi.hoisted(() => ({ asked: [] as readonly string[], answer: new Map() }));
vi.mock('@keelgate/components', async (original) => ({
  ...(await original<typeof import('@keelgate/components')>()),
  useRunQueue: (ids: readonly string[]) => {
    queue.asked = ids;
    return { queue: queue.answer, reload: vi.fn() };
  },
}));
vi.mock('../_services/runs-api', () => ({
  fetchRunsPage: (query: URLSearchParams) => {
    openPage.query = query.toString();
    return Promise.resolve({ page: { runs: openPage.runs, nextCursor: null }, error: null });
  },
}));

import { RunsPage } from './runs-page';

const run: RunWithAttribution = {
  id: 'run-1',
  tenant_id: 't',
  agent_type_id: 'agt',
  agent_name: 'Coder',
  agent_slug: 'coder',
  state: 'completed',
  instance_id: '',
  created_by: 'usr',
  started_at: '2026-11-25T10:00:00Z',
  completed_at: '2026-11-25T10:04:12Z',
  created_at: '2026-11-25T10:00:00Z',
  updated_at: '2026-11-25T10:00:00Z',
  summary: 'Fix the flaky test',
};

const withFeed = (over: Partial<RunsFeed> = {}) => {
  feed.current = {
    runs: [],
    loading: false,
    provisional: false,
    error: null,
    retry: vi.fn(),
    pageIndex: 0,
    hasNewer: false,
    hasOlder: false,
    newer: vi.fn(),
    older: vi.fn(),
    pageLoading: false,
    pageError: null,
    freshCount: 0,
    showFresh: vi.fn(),
    reconnecting: false,
    liveIds: new Set(),
    ...over,
  };
};

const STATS = {
  total: 0,
  triggered: 0,
  completed: 0,
  failed: 2,
  durations: {
    median_ms: 0,
    p95_ms: 0,
    p99_ms: 0,
    longest_ms: 0,
    capped: false,
    buckets: [],
    overflow: 0,
  },
  current: {
    total: 148,
    by_state: { idle: 3, failed: 9, budget_exhausted: 2 },
    live: 4,
    live_by_agent_type: {},
    longest_live_ms: 0,
  },
};

const choice = (name: RegExp) => screen.getByRole('button', { name });

let replaceState: ReturnType<typeof vi.spyOn>;

beforeEach(() => {
  // The page writes filter changes with the history API.
  replaceState = vi.spyOn(window.history, 'replaceState').mockImplementation(() => {});
  replaceState.mockClear();
  nav.search = '';
  openPage.runs = [];
  openPage.query = '';
  queue.asked = [];
  queue.answer = new Map();
  withFeed();
  counts.current = { status: 'ready', stats: STATS };
});

describe('RunsPage', () => {
  it('names the agents that went on with a waiting run, which then waits for nobody', async () => {
    const next = { agent_slug: 'scoper', agent_name: 'Scoper', created_at: run.updated_at };
    openPage.runs = [
      {
        ...run,
        id: 'run-w',
        state: 'idle',
        completed_at: null,
        handed_to: [{ ...next, run_id: 'run-2', state: 'active' as const }],
      },
    ];
    withFeed({ runs: [run] });
    renderWithProviders(<RunsPage />);
    const card = within(await screen.findByRole('region', { name: 'In progress' }));
    expect(card.getByText('Coder')).toBeInTheDocument();
    expect(card.getByRole('link', { name: 'Scoper' })).toHaveAttribute(
      'href',
      expect.stringContaining('/agents/scoper/runs/run-2'),
    );
    expect(card.getByText('Handed on')).toBeInTheDocument();
    expect(card.queryByText('Waiting for a reply')).not.toBeInTheDocument();
  });

  it('says what a queued run waits for, on its card and in the list, and asks for no other run', async () => {
    const agent = { id: 'agt', slug: 'coder', name: 'Coder' };
    const wait = { agent, reason: 'agent_limit', since: run.created_at, running: 1, limit: 1 };
    queue.answer = new Map([
      ['run-q', { ...wait, run_id: 'run-q', place: 1 }],
      ['run-r', { ...wait, run_id: 'run-r', place: 2 }],
      ['run-1', { ...wait, run_id: 'run-1', place: 3 }],
    ]);
    const queued = { ...run, id: 'run-q', state: 'pending' as const, completed_at: null };
    openPage.runs = [queued];
    withFeed({ runs: [run] });
    const { unmount } = renderWithProviders(<RunsPage />);
    const card = within(await screen.findByRole('region', { name: 'In progress' }));
    expect(
      card.getByText(/^Waiting for Coder: 1 of 1 run is at work\. First in line/),
    ).toBeVisible();
    // The run that has ended says nothing, though an old answer names it.
    expect(screen.queryByText(/Third in line/)).not.toBeInTheDocument();
    expect(queue.asked).toEqual(['run-q']);
    unmount();

    nav.search = 'quick=waiting';
    openPage.runs = [];
    withFeed({ runs: [{ ...queued, id: 'run-r' }] });
    renderWithProviders(<RunsPage />);
    expect(screen.getByText(/Second in line/)).toBeVisible();
  });

  it('offers Clear filters when the filters match nothing, and clearing resets them', () => {
    nav.search = 'trigger_kind=webhook';
    renderWithProviders(<RunsPage />);
    expect(screen.getByText('No runs match these filters')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Clear filters' }));
    expect(screen.getByText('No runs yet')).toBeInTheDocument();
    expect(replaceState).toHaveBeenLastCalledWith(null, '', '/runs');
  });

  it('shows a failed first page as an error with a retry', () => {
    withFeed({ error: 'Could not load runs.' });
    renderWithProviders(<RunsPage />);
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(feed.current.retry).toHaveBeenCalled();
    expect(screen.getByText('Runs did not load')).toBeInTheDocument();
  });

  it('keeps loaded rows under a reload error and marks live runs New', () => {
    withFeed({ runs: [run], error: 'Could not load runs.', liveIds: new Set(['run-1']) });
    renderWithProviders(<RunsPage />);
    expect(screen.getByRole('alert')).toHaveTextContent('Could not load runs.');
    expect(screen.getByText('Fix the flaky test')).toBeInTheDocument();
    expect(screen.getByText('New')).toBeInTheDocument();
  });

  it('opens a run marked as coming from the Runs page', () => {
    withFeed({ runs: [run] });
    renderWithProviders(<RunsPage />);
    expect(screen.getByRole('link', { name: 'Fix the flaky test' })).toHaveAttribute(
      'href',
      '/agents/coder/runs/run-1?from=runs',
    );
  });

  it('restores the filters from the URL and carries them to the run it opens', () => {
    nav.search = 'quick=bogus&trigger_kind=webhook&q=flaky';
    withFeed({ runs: [run] });
    renderWithProviders(<RunsPage />);
    expect(screen.getByLabelText('Filter by source')).toHaveValue('webhook');
    expect(screen.getByPlaceholderText('Search runs…')).toHaveValue('flaky');
    // The unknown quick filter reads as All; the URL is left as it is until a filter changes.
    expect(choice(/^All/)).toHaveAttribute('aria-pressed', 'true');
    expect(replaceState).not.toHaveBeenCalled();
    expect(screen.getByRole('link', { name: 'Fix the flaky test' })).toHaveAttribute(
      'href',
      '/agents/coder/runs/run-1?from=runs&runs=trigger_kind%3Dwebhook%26q%3Dflaky',
    );
  });

  it('writes a filter change to the URL with a history replace', () => {
    withFeed({ runs: [run] });
    renderWithProviders(<RunsPage />);
    expect(replaceState).not.toHaveBeenCalled();
    fireEvent.change(screen.getByLabelText('Filter by source'), { target: { value: 'event' } });
    expect(replaceState).toHaveBeenCalledWith(null, '', '/runs?trigger_kind=event');
  });

  it('keeps query params it does not own', () => {
    nav.search = 'agent=new';
    withFeed({ runs: [run] });
    renderWithProviders(<RunsPage />);
    fireEvent.change(screen.getByLabelText('Filter by source'), { target: { value: 'event' } });
    expect(replaceState).toHaveBeenCalledWith(null, '', '/runs?agent=new&trigger_kind=event');
  });

  it('follows a link to bare /runs instead of putting the filters back', () => {
    nav.search = 'trigger_kind=webhook';
    withFeed({ runs: [run] });
    const { rerender } = renderWithProviders(<RunsPage />);
    nav.search = '';
    rerender(<RunsPage />);
    expect(screen.getByLabelText('Filter by source')).toHaveValue('');
    expect(replaceState).not.toHaveBeenCalled();
  });

  it('counts each state from the run stats and filters the list by the one picked', () => {
    withFeed({ runs: [run] });
    renderWithProviders(<RunsPage />);
    expect(choice(/^Waiting/)).toHaveTextContent('3');
    expect(choice(/^Running/)).toHaveTextContent('4');
    expect(choice(/^Failed/)).toHaveTextContent('11');
    expect(choice(/^All/)).toHaveTextContent('148');
    fireEvent.click(choice(/^Waiting/));
    expect(choice(/^Waiting/)).toHaveAttribute('aria-pressed', 'true');
    expect(replaceState).toHaveBeenLastCalledWith(null, '', '/runs?quick=waiting');
  });

  it('shows runs of every state again with All', () => {
    nav.search = 'quick=waiting';
    withFeed({ runs: [run] });
    renderWithProviders(<RunsPage />);
    fireEvent.click(choice(/^All/));
    expect(replaceState).toHaveBeenLastCalledWith(null, '', '/runs');
  });

  it('shows a dash for each count that cannot be read, and still filters', () => {
    counts.current = { status: 'unavailable', stats: null };
    withFeed({ runs: [run] });
    renderWithProviders(<RunsPage />);
    expect(choice(/^Waiting/)).toHaveTextContent('–');
    expect(choice(/^All/)).toHaveTextContent('–');
    fireEvent.click(choice(/^Failed/));
    expect(replaceState).toHaveBeenLastCalledWith(null, '', '/runs?quick=failed');
  });

  it('limits to my runs together with a state', () => {
    withFeed({ runs: [run] });
    renderWithProviders(<RunsPage />);
    fireEvent.click(screen.getByRole('button', { name: 'Mine' }));
    fireEvent.click(choice(/^Failed/));
    expect(replaceState).toHaveBeenLastCalledWith(null, '', '/runs?quick=failed&mine=true');
  });

  it('reads an older quick=mine link as Mine', () => {
    nav.search = 'quick=mine';
    withFeed({ runs: [run] });
    renderWithProviders(<RunsPage />);
    expect(screen.getByRole('button', { name: 'Mine' })).toHaveAttribute('aria-pressed', 'true');
    expect(choice(/^All/)).toHaveAttribute('aria-pressed', 'true');
  });

  it('clears every filter, the search too, when nothing matches', () => {
    nav.search = 'quick=failed&mine=true&q=flaky';
    renderWithProviders(<RunsPage />);
    expect(screen.getByPlaceholderText('Search runs…')).toHaveValue('flaky');
    fireEvent.click(screen.getByRole('button', { name: 'Clear filters' }));
    expect(replaceState).toHaveBeenLastCalledWith(null, '', '/runs');
    expect(screen.getByText('No runs yet')).toBeInTheDocument();
  });

  it('offers Start work, with no filters, when there is no run', () => {
    renderWithProviders(<RunsPage />);
    expect(screen.getByText('Start work with an agent, or let a trigger start it.')).toBeVisible();
    expect(screen.getAllByRole('link', { name: 'Start work' })).toHaveLength(2);
    expect(screen.queryByRole('group', { name: 'Runs by state' })).toBeNull();
    expect(screen.queryByPlaceholderText('Search runs…')).toBeNull();
  });

  it('names a run state in words and does not read the icon twice', () => {
    withFeed({ runs: [{ ...run, state: 'budget_exhausted' }] });
    renderWithProviders(<RunsPage />);
    expect(screen.getByText('Stopped at budget after 4m 12s')).toBeInTheDocument();
    expect(screen.queryByRole('img', { name: 'Budget exhausted' })).toBeNull();
  });

  it('names the filters a link came with, and takes each away', () => {
    nav.search =
      'error=out_of_memory&ended_after=2026-12-20T09:00:00Z&ended_before=2026-12-20T12:00:00Z';
    withFeed({ runs: [run] });
    renderWithProviders(<RunsPage />);
    const only = screen.getByRole('group', { name: 'Only' });
    expect(
      within(only).getByRole('button', { name: /^Remove the filter: Ended Dec 20, / }),
    ).toBeInTheDocument();
    fireEvent.click(
      within(only).getByRole('button', { name: 'Remove the filter: Ran out of memory' }),
    );
    const written = String(replaceState.mock.lastCall?.[2]);
    expect(written).not.toContain('error=');
    expect(written).toContain('ended_after=');
    fireEvent.click(within(only).getByRole('button', { name: /^Remove the filter: Ended/ }));
    expect(screen.queryByRole('group', { name: 'Only' })).toBeNull();
  });

  it('names the outcome a link came with, and picking a state takes it away', () => {
    nav.search = 'quick=failed&outcome=failed';
    withFeed({ runs: [run] });
    renderWithProviders(<RunsPage />);
    expect(
      screen.getByRole('button', { name: 'Remove the filter: Failed, not stopped at a budget' }),
    ).toBeInTheDocument();
    fireEvent.click(choice(/^All/));
    expect(replaceState).toHaveBeenLastCalledWith(null, '', '/runs');
    expect(screen.queryByRole('group', { name: 'Only' })).toBeNull();
  });

  it('drops an agent from the URL that the viewer cannot read', async () => {
    nav.search = 'agent_type_id=agt_gone';
    renderWithProviders(<RunsPage />);
    await waitFor(() => expect(replaceState).toHaveBeenCalledWith(null, '', '/runs'));
  });

  it('disables Older until the page read after the stream opens replaces the shown rows', () => {
    withFeed({ runs: [run], hasOlder: true, provisional: true });
    const { rerender } = renderWithProviders(<RunsPage />);
    expect(screen.getByRole('button', { name: 'Older' })).toBeDisabled();
    withFeed({ runs: [run], hasOlder: true, provisional: false });
    rerender(<RunsPage />);
    expect(screen.getByRole('button', { name: 'Older' })).toBeEnabled();
  });

  it('opens at the top of the window and scrolls to the top only when the page changes', () => {
    const scroll = vi.fn();
    Element.prototype.scrollIntoView = scroll;
    withFeed({ runs: [run], hasOlder: true });
    const { rerender } = renderWithProviders(<RunsPage />);
    expect(scroll).not.toHaveBeenCalled();
    withFeed({ runs: [run], hasNewer: true, pageIndex: 1 });
    rerender(<RunsPage />);
    expect(scroll).toHaveBeenCalledTimes(1);
  });

  it('groups runs by day and says how each one went', () => {
    const now = Date.now();
    const at = (ms: number) => new Date(now - ms).toISOString();
    withFeed({
      runs: [
        { ...run, created_at: at(0), tool_calls: 18, usage: { cost_usd: 0.32 } as never },
        { ...run, id: 'run-2', summary: 'Older work', created_at: '2020-01-06T10:00:00Z' },
      ],
    });
    renderWithProviders(<RunsPage />);
    const today = within(screen.getByRole('region', { name: 'Today' }));
    expect(today.getByText('Completed in 4m 12s')).toBeInTheDocument();
    expect(today.getByText('Coder, 18 tool calls, $0.32')).toBeInTheDocument();
    const older = within(screen.getByRole('region', { name: /Jan 6, 2020/ }));
    expect(older.getByRole('link', { name: 'Older work' })).toBeInTheDocument();
  });

  it('shows runs in progress as cards, once, under the filters in use', async () => {
    nav.search = 'mine=true';
    const idle = { ...run, id: 'run-w', state: 'idle', completed_at: null, summary: 'Asks you' };
    openPage.runs = [idle];
    withFeed({ runs: [idle as RunWithAttribution, run] });
    renderWithProviders(<RunsPage />);
    const cards = within(await screen.findByRole('region', { name: 'In progress' }));
    expect(cards.getByText('Waiting for a reply')).toBeInTheDocument();
    expect(screen.getAllByRole('link', { name: 'Asks you' })).toHaveLength(1);
    expect(cards.queryByText('Fix the flaky test')).toBeNull();
    const asked = new URLSearchParams(openPage.query);
    expect(asked.get('mine')).toBe('true');
    expect(asked.get('state')).toContain('idle');
  });

  it('shows no cards when nothing is in progress or a state is chosen', () => {
    withFeed({ runs: [run] });
    const { unmount } = renderWithProviders(<RunsPage />);
    expect(screen.queryByRole('region', { name: 'In progress' })).toBeNull();
    unmount();
    nav.search = 'quick=waiting';
    withFeed({ runs: [{ ...run, state: 'idle' }] });
    renderWithProviders(<RunsPage />);
    expect(screen.queryByRole('region', { name: 'In progress' })).toBeNull();
    expect(screen.getByText('Waiting for a reply')).toBeInTheDocument();
  });

  it('lists the filters beside the timeline on a wide screen', () => {
    setViewportWidth(VIEWPORT.desktop);
    withFeed({ runs: [run] });
    renderWithProviders(<RunsPage />);
    expect(screen.queryByLabelText('Filter by source')).not.toBeInstanceOf(HTMLSelectElement);
    const sources = within(screen.getByRole('group', { name: 'Filter by source' }));
    fireEvent.click(sources.getByRole('button', { name: 'Schedules' }));
    expect(sources.getByRole('button', { name: 'Schedules' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
    expect(replaceState).toHaveBeenLastCalledWith(null, '', '/runs?trigger_kind=scheduled');
    vi.restoreAllMocks();
  });

  it('says when the live stream is reconnecting', () => {
    withFeed({ reconnecting: true });
    renderWithProviders(<RunsPage />);
    expect(screen.getByText('Live updates stopped. Reconnecting.')).toBeInTheDocument();
  });
});
