import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithProviders as render } from '@keelgate/test-utils';
import type { RunView } from '../_lib/run-view';
import { SessionsPane } from './sessions-pane';

const search = vi.hoisted(() => ({ params: new URLSearchParams() }));
vi.mock('next/navigation', () => ({ useSearchParams: () => search.params }));

const run = {
  id: 'run-1',
  agent: { name: 'Code reviewer', slug: 'code-reviewer' },
  durationMs: 0,
} as RunView;

const earlier = [
  {
    id: 'run-0',
    label: 'An earlier run',
    meta: '3h',
    running: false,
    waiting: false,
    failed: false,
  },
];

const renderPane = (query: string) => {
  search.params = new URLSearchParams(query);
  render(<SessionsPane run={run} subagents={[]} earlier={earlier} earlierError={null} />);
};

describe('SessionsPane back link', () => {
  beforeEach(() => {
    search.params = new URLSearchParams();
  });

  it('returns to the agent when the run was not opened from the Runs page', () => {
    renderPane('');
    expect(screen.getByRole('link', { name: 'Back to Code reviewer' })).toHaveAttribute(
      'href',
      '/agents/code-reviewer',
    );
    expect(screen.getByRole('link', { name: /An earlier run/ })).toHaveAttribute(
      'href',
      '/agents/code-reviewer/runs/run-0',
    );
  });

  it('returns to the Runs page and keeps the origin on other runs when opened from it', () => {
    renderPane('from=runs');
    expect(screen.getByRole('link', { name: 'All runs' })).toHaveAttribute('href', '/runs');
    expect(screen.getByRole('link', { name: /An earlier run/ })).toHaveAttribute(
      'href',
      '/agents/code-reviewer/runs/run-0?from=runs',
    );
  });

  it('returns to the Runs page with the filters it was opened under', () => {
    renderPane('from=runs&runs=quick%3Dmine%26q%3Dretry');
    expect(screen.getByRole('link', { name: 'All runs' })).toHaveAttribute(
      'href',
      '/runs?quick=mine&q=retry',
    );
    expect(screen.getByRole('link', { name: /An earlier run/ })).toHaveAttribute(
      'href',
      '/agents/code-reviewer/runs/run-0?from=runs&runs=quick%3Dmine%26q%3Dretry',
    );
  });

  it('ignores any other origin', () => {
    renderPane('from=https://example.com');
    expect(screen.getByRole('link', { name: 'Back to Code reviewer' })).toHaveAttribute(
      'href',
      '/agents/code-reviewer',
    );
  });
});

describe('SessionsPane chain', () => {
  const chainRun = (id: string, label: string, current = false) => ({
    id,
    slug: 'builder',
    label,
    meta: '08:00',
    running: false,
    waiting: false,
    failed: false,
    outcome: { words: 'Completed', tone: 'good' as const, cut: false },
    spanMs: 24 * 60_000,
    current,
    cost: '$0.42' as string | null,
  });

  beforeEach(() => {
    search.params = new URLSearchParams();
  });

  it('lists the chain with the open run in place, and how one that was cut short ended', async () => {
    const runs = [
      {
        ...chainRun('run-a', 'Classifier'),
        failed: true,
        outcome: { words: 'Failed', tone: 'bad' as const, cut: true },
      },
      chainRun('run-1', 'Open run', true),
    ];
    render(
      <SessionsPane
        run={run}
        subagents={[]}
        earlier={[
          ...earlier,
          {
            id: 'run-a',
            label: 'Same run',
            meta: '1h',
            running: false,
            waiting: false,
            failed: false,
          },
        ]}
        earlierError={null}
        chain={{ runs, handedTo: [], linkedBy: 'CON-355', total: null, error: null }}
      />,
    );
    expect(screen.getByRole('list', { name: 'Runs of the chain' })).toBeInTheDocument();
    expect(screen.getByText('CON-355')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: /Classifier/ })).toHaveAttribute(
      'href',
      '/agents/builder/runs/run-a',
    );
    // The open run is a row, not a link, and a chain run is not repeated under other runs.
    expect(screen.getByText('Open run').closest('a')).toBeNull();
    expect(screen.getByRole('img', { name: 'Failed' })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: /Classifier 24m 08:00, failed/ })).toBeInTheDocument();
    // Beside a chain the agent's other runs are folded away.
    expect(screen.queryByRole('link', { name: /An earlier run/ })).toBeNull();
    await userEvent.click(screen.getByRole('button', { name: 'Other runs of Code reviewer' }));
    expect(screen.queryByText('Same run')).toBeNull();
    expect(screen.getByRole('link', { name: /An earlier run/ })).toBeInTheDocument();
  });

  it('keeps the run alone with the error when the chain read failed', () => {
    render(
      <SessionsPane
        run={run}
        subagents={[]}
        earlier={earlier}
        earlierError={null}
        chain={{
          runs: [],
          handedTo: [],
          linkedBy: null,
          total: null,
          error: 'The chain’s runs could not be loaded.',
        }}
      />,
    );
    expect(screen.getByText('This run')).toBeInTheDocument();
    expect(screen.getByText('Main session')).toBeInTheDocument();
    expect(screen.getByText('The chain’s runs could not be loaded.')).toBeInTheDocument();
  });

  it('shows what each run and the whole chain cost, and says when runs are hidden', () => {
    const pane = (note: string | null) => (
      <SessionsPane
        run={run}
        subagents={[]}
        earlier={[]}
        earlierError={null}
        chain={{
          runs: [
            chainRun('run-a', 'Classifier'),
            { ...chainRun('run-1', 'Open run', true), cost: '$3.10' },
            { ...chainRun('run-b', 'From an older server'), cost: null },
          ],
          handedTo: [],
          linkedBy: 'CON-355',
          total: { words: '3 runs, 48m, $3.52', note },
          error: null,
        }}
      />
    );
    const { rerender } = render(pane(null));
    expect(screen.getByRole('link', { name: /Classifier.*\$0\.42$/ })).toBeInTheDocument();
    expect(screen.getByText('$3.10')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: /From an older server.*08:00$/ })).toBeInTheDocument();
    expect(screen.getByText('3 runs, 48m, $3.52')).toBeInTheDocument();
    expect(screen.queryByText(/hidden/)).toBeNull();

    rerender(pane('Of the runs you may see. Others are hidden.'));
    expect(screen.getByText('Of the runs you may see. Others are hidden.')).toBeInTheDocument();
  });
});

describe('SessionsPane width', () => {
  it('changes with the keys on its edge, and has no edge in a drawer', async () => {
    const pane = (drawer: boolean) => (
      <SessionsPane run={run} subagents={[]} earlier={[]} earlierError={null} drawer={drawer} />
    );
    const { rerender } = render(pane(false));
    const edge = screen.getByRole('separator', { name: 'Width of the runs' });
    expect(edge).toHaveAttribute('aria-valuenow', '248');
    edge.focus();
    await userEvent.keyboard('{ArrowRight}');
    expect(edge).toHaveAttribute('aria-valuenow', '256');
    expect(edge.parentElement).toHaveStyle({ width: '256px' });
    rerender(pane(true));
    expect(screen.queryByRole('separator')).toBeNull();
  });
});
