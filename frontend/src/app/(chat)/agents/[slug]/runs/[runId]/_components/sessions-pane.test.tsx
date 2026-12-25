import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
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
  { id: 'run-0', label: 'An earlier run', meta: '3h', running: false, failed: false },
];

const renderPane = (query: string) => {
  search.params = new URLSearchParams(query);
  render(<SessionsPane run={run} rows={[]} earlier={earlier} earlierError={null} />);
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
    failed: false,
    current,
    cost: '$0.42' as string | null,
  });

  beforeEach(() => {
    search.params = new URLSearchParams();
  });

  it('lists the chain with the open run in place and its label aside', () => {
    const runs = [
      { ...chainRun('run-a', 'Classifier'), failed: true },
      chainRun('run-1', 'Open run', true),
    ];
    render(
      <SessionsPane
        run={run}
        rows={[]}
        earlier={[
          ...earlier,
          { id: 'run-a', label: 'Same run', meta: '1h', running: false, failed: false },
        ]}
        earlierError={null}
        chain={{ runs, handedTo: [], linkedBy: 'CON-355', total: null, error: null }}
      />,
    );
    expect(screen.getByText('This chain')).toBeInTheDocument();
    expect(screen.getByText('CON-355')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: /Classifier/ })).toHaveAttribute(
      'href',
      '/agents/builder/runs/run-a',
    );
    // The open run is a row, not a link, and a chain run is not repeated under other runs.
    expect(screen.getByText('Open run').closest('a')).toBeNull();
    expect(screen.getByRole('img', { name: 'Failed' })).toBeInTheDocument();
    expect(screen.queryByText('Same run')).toBeNull();
    expect(screen.getByRole('link', { name: /An earlier run/ })).toBeInTheDocument();
  });

  it('keeps the run alone with the error when the chain read failed', () => {
    render(
      <SessionsPane
        run={run}
        rows={[]}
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
        rows={[]}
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
          total: { label: 'Total, 3 runs', cost: '$3.52', note },
          error: null,
        }}
      />
    );
    const { rerender } = render(pane(null));
    expect(screen.getByRole('link', { name: /Classifier.*\$0\.42$/ })).toBeInTheDocument();
    expect(screen.getByText('$3.10')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: /From an older server.*08:00$/ })).toBeInTheDocument();
    expect(screen.getByText('Total, 3 runs')).toBeInTheDocument();
    expect(screen.getByText('$3.52')).toBeInTheDocument();
    expect(screen.queryByText(/hidden/)).toBeNull();

    rerender(pane('Of the runs you may see. Others are hidden.'));
    expect(screen.getByText('Of the runs you may see. Others are hidden.')).toBeInTheDocument();
  });
});
