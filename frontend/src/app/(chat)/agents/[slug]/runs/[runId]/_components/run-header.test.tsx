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

const LABELS = /Queued|Starting|Working|Completed|Failed|Waiting for a reply|Budget spent/;

describe('RunHeader state label', () => {
  it('shows no state label while the state is unknown', () => {
    const { container } = render(<RunHeader run={view()} />);
    expect(container.textContent).not.toMatch(LABELS);
  });

  it('reads "Queued" for a pending run, as the list of runs does', () => {
    const { container } = render(<RunHeader run={view({ state: 'pending' })} />);
    expect(container.textContent).toContain('Queued');
    expect(container.textContent).not.toContain('Starting');
  });

  it('reads "Starting" for a starting run', () => {
    const { container } = render(<RunHeader run={view({ state: 'starting' })} />);
    expect(container.textContent).toContain('Starting');
  });
});

describe('RunHeader wait', () => {
  it('says under the title what a queued run waits for', () => {
    render(
      <RunHeader
        run={view({ state: 'pending' })}
        wait={{
          run_id: 'run-1',
          agent: { id: 'a', slug: 'code-reviewer', name: 'Code reviewer' },
          reason: 'agent_limit',
          since: '2026-11-11T01:00:00Z',
          running: 2,
          limit: 2,
          place: 1,
        }}
      />,
    );
    expect(
      screen.getByText('Waiting for Code reviewer: 2 of 2 runs are at work. First in line.'),
    ).toBeInTheDocument();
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
    expect(screen.getByText(/^\d\d:00, 1m 51s$/)).toBeInTheDocument();
    expect(screen.getByText('$0.04 of $5.00')).toBeInTheDocument();
    expect(screen.queryByText('Elapsed')).toBeNull();
    expect(screen.queryByText('Spend')).toBeNull();
  });

  it('draws the plan bar only for a run at work with a plan', () => {
    const plan = view({
      state: 'active',
      entries: [
        {
          type: 'plan',
          id: 'p',
          plan: {
            items: [
              { text: 'a', status: 'done' },
              { text: 'b', status: 'active' },
            ],
          },
        },
      ],
    });
    const { rerender } = render(<RunHeader run={view({ state: 'active' })} />);
    expect(screen.queryByRole('progressbar')).toBeNull();
    rerender(<RunHeader run={plan} />);
    expect(screen.getByRole('progressbar')).toBeInTheDocument();
    rerender(<RunHeader run={{ ...plan, state: 'completed' }} />);
    expect(screen.queryByRole('progressbar')).toBeNull();
    expect(screen.getByText('Plan 1 of 2')).toBeInTheDocument();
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
      <RunHeader onDetails={() => {}} run={view({ sources: [trigger, inherited] })} />,
    );
    expect(container.textContent).not.toContain('other');
    rerender(<RunHeader onDetails={() => {}} run={view({ sources: [trigger, inherited, own] })} />);
    expect(container.textContent).toContain('mine');
    // Beside the rail, which lists the links, the header leaves them out.
    rerender(<RunHeader run={view({ sources: [trigger, inherited, own] })} />);
    expect(container.textContent).not.toContain('mine');
  });

  it("opens the run's own pull request, never one of another run or an unsafe address", () => {
    const pr = (over: object) => ({
      kind: 'pull_request' as const,
      url: 'https://github.com/o/r/pull/7',
      label: 'PR #7',
      ...over,
    });
    const { rerender } = render(<RunHeader run={view({ sources: [pr({})] })} />);
    expect(screen.getByRole('link', { name: 'Open PR #7' })).toHaveAttribute(
      'href',
      'https://github.com/o/r/pull/7',
    );
    rerender(
      <RunHeader
        run={view({ sources: [pr({ origin: 'inherited' }), pr({ url: 'javascript:alert(1)' })] })}
      />,
    );
    expect(screen.queryByRole('link', { name: 'Open PR #7' })).toBeNull();
  });
});
