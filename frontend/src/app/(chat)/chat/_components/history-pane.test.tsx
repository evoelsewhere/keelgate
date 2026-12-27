import { describe, expect, it, vi } from 'vitest';
import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { RunWithAttribution } from '@keelgate/shared/api';
import type { RunView } from '@keelgate/app/(chat)/agents/[slug]/runs/[runId]/_lib/run-view';
import { renderWithProviders as render } from '@keelgate/test-utils';
import { HistoryPane } from './history-pane';

const run = (id: string, summary: string, agent_slug?: string) =>
  ({
    id,
    summary,
    agent_slug,
    state: 'completed',
    created_at: new Date().toISOString(),
  }) as RunWithAttribution;

const own = (runs: RunWithAttribution[]) => ({ runs, error: null, loaded: true });

const open = {
  run: { id: 'run-open', summary: 'Add retries to the relay', durationMs: 0 } as RunView,
  subagents: [],
};

describe('HistoryPane', () => {
  it('opens each of the viewer’s runs on the run page with from=chat', () => {
    render(<HistoryPane own={own([run('run-1', 'Fix the flaky test', 'coder')])} />);
    expect(screen.getByRole('link', { name: /Fix the flaky test/ })).toHaveAttribute(
      'href',
      '/agents/coder/runs/run-1?from=chat',
    );
    expect(screen.getByRole('link', { name: 'Runs' })).toHaveAttribute('href', '/runs');
  });

  it('shows the open run first and links New run to an empty chat page', () => {
    render(
      <HistoryPane
        own={own([run('run-open', 'Old title', 'coder'), run('run-1', 'Earlier', 'coder')])}
        open={open}
      />,
    );
    const labels = screen.getAllByText(/Add retries to the relay|Earlier|Old title/);
    expect(labels.map((l) => l.textContent)).toEqual(['Add retries to the relay', 'Earlier']);
    expect(screen.getByRole('link', { name: /New run/ })).toHaveAttribute('href', '/chat');
  });

  it.each(['pending', 'starting', 'active'] as const)(
    'marks the open run running while it is %s',
    (state) => {
      render(<HistoryPane own={own([])} open={{ ...open, run: { ...open.run, state } }} />);
      expect(screen.getByLabelText('Running')).toBeInTheDocument();
    },
  );

  it('marks the open run waiting while it waits for a reply', () => {
    render(<HistoryPane own={own([])} open={{ ...open, run: { ...open.run, state: 'idle' } }} />);
    expect(screen.getByLabelText('Waiting')).toBeInTheDocument();
  });

  it.each([
    ['failed', 'Failed'],
    ['budget_exhausted', 'Failed'],
    ['idle', 'Waiting'],
    ['pending', 'Waiting'],
    ['active', 'Running'],
    ['completed', 'Done'],
  ] as const)('marks an earlier run that is %s as %s', (state, mark) => {
    render(<HistoryPane own={own([{ ...run('run-1', 'Earlier', 'coder'), state }])} />);
    expect(screen.getByLabelText(mark)).toBeInTheDocument();
  });

  it('marks the open run done once it ended', () => {
    render(
      <HistoryPane own={own([])} open={{ ...open, run: { ...open.run, state: 'completed' } }} />,
    );
    expect(screen.getByLabelText('Done')).toBeInTheDocument();
  });

  it('does not link New run on the empty chat page, and says where runs will appear', () => {
    render(<HistoryPane own={own([])} />);
    expect(screen.queryByRole('link', { name: /New run/ })).toBeNull();
    expect(screen.getByText('Runs you start appear here.')).toBeInTheDocument();
  });

  it('shows that the runs are loading rather than that there are none', () => {
    render(<HistoryPane own={{ runs: [], error: null, loaded: false }} />);
    expect(screen.getByRole('status', { name: 'Loading your runs' })).toBeInTheDocument();
    expect(screen.queryByText('Runs you start appear here.')).toBeNull();
  });

  it('says that the runs did not load, and reads them again', async () => {
    const retry = vi.fn();
    render(<HistoryPane own={{ runs: [], error: 'Gateway timeout.', loaded: true, retry }} />);
    expect(screen.getByText('Your runs did not load.')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(retry).toHaveBeenCalled();
  });

  it('leaves a run without an agent slug unlinked', () => {
    render(<HistoryPane own={own([run('run-1', 'Orphan')])} />);
    expect(screen.queryByRole('link', { name: /Orphan/ })).toBeNull();
  });
});
