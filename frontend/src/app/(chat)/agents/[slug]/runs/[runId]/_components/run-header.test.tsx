import { describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import type { RunView } from '../_lib/run-view';
import { RunHeader } from './run-header';

vi.mock('../_lib/run-layout', () => ({ useRunLayout: () => 'desktop' }));

const view = (over: Partial<RunView> = {}): RunView =>
  ({
    id: 'run-1',
    summary: 'Review a pull request',
    agent: { name: 'Code reviewer', slug: 'code-reviewer' },
    harness: 'claude-code',
    model: '',
    startedAt: '2026-11-11T01:00:00Z',
    durationMs: 0,
    spend: { usd: 0 },
    sources: [],
    entries: [],
    ...over,
  }) as RunView;

const LABELS = /Starting|Working|Completed|Failed|Waiting for a reply|Budget spent/;

describe('RunHeader state label', () => {
  it('shows no state label while the state is unknown', () => {
    const { container } = render(<RunHeader run={view()} />);
    expect(container.textContent).not.toMatch(LABELS);
  });

  it('reads "Starting" for a pending run', () => {
    const { container } = render(<RunHeader run={view({ state: 'pending' })} />);
    expect(container.textContent).toContain('Starting');
  });
});

describe('RunHeader state line', () => {
  it('states the agent, the time and the spend under the title, and each once', () => {
    render(
      <RunHeader
        run={view({ state: 'active', durationMs: 111_000, spend: { usd: 0.04, limitUsd: 5 } })}
      />,
    );
    expect(screen.getByText('Code reviewer')).toBeInTheDocument();
    expect(screen.getByText('1m 51s')).toBeInTheDocument();
    expect(screen.getByText('$0.04 of $5.00')).toBeInTheDocument();
    expect(screen.queryByText('Elapsed')).toBeNull();
    expect(screen.queryByText('Spend')).toBeNull();
  });

  it('draws the plan bar only for a run with a plan', () => {
    render(<RunHeader run={view({ state: 'completed' })} />);
    expect(screen.queryByRole('progressbar')).toBeNull();
  });
});

describe('RunHeader branch', () => {
  it("shows the run's own branch and never one inherited from another run", () => {
    const inherited = {
      kind: 'branch' as const,
      url: 'https://github.com/o/r/tree/other',
      label: 'branch other',
      origin: 'inherited' as const,
      from_run: 'run-2',
    };
    const trigger = {
      kind: 'trigger' as const,
      url: 'https://github.com/o/r/pull/1',
      label: 'PR #1',
    };
    const own = {
      kind: 'branch' as const,
      url: 'https://github.com/o/r/tree/mine',
      label: 'branch mine',
    };
    const { container, rerender } = render(
      <RunHeader run={view({ sources: [trigger, inherited] })} />,
    );
    expect(container.textContent).not.toContain('other');
    rerender(<RunHeader run={view({ sources: [trigger, inherited, own] })} />);
    expect(container.textContent).toContain('mine');
  });
});
