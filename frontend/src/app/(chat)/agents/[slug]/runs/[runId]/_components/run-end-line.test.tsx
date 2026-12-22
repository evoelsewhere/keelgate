import { describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import type { RunView } from '../_lib/run-view';
import { EndLine } from './run-end-line';

vi.mock('../_lib/run-layout', () => ({ useRunLayout: () => 'desktop' }));

const view = (over: Partial<RunView> = {}): RunView =>
  ({
    id: 'run-1',
    agent: { name: 'Code reviewer', slug: 'code-reviewer' },
    state: 'completed',
    durationMs: 132_000,
    spend: { usd: 0.07 },
    ...over,
  }) as RunView;

const draw = (run: RunView, canRun = true) =>
  render(<EndLine run={run} canRaiseBudget canRun={canRun} />);

describe('EndLine', () => {
  it('says how the run ended and leaves time and spend to the header', () => {
    const { container } = draw(view());

    expect(screen.getByText('Completed')).toBeInTheDocument();
    expect(container.textContent).not.toMatch(/2m|\$0\.07/);
  });

  it('keeps the reason, the limit and the reset of a spent budget', () => {
    const { container } = draw(
      view({
        state: 'budget_exhausted',
        budgetStop: { whose: 'the agent budget', limitUsd: 5, resets: 'on 1 January' },
      }),
    );

    expect(screen.getByText('Stopped: the agent budget of $5.00 is spent')).toBeInTheDocument();
    expect(container.textContent).toContain(
      'Model calls were refused. The budget resets on 1 January.',
    );
    expect(container.textContent).not.toContain('$0.07');
  });

  it('opens a new run with the same agent', () => {
    draw(view());

    expect(screen.getByRole('link', { name: 'New run' })).toHaveAttribute(
      'href',
      '/chat?agent=code-reviewer',
    );
  });

  it('offers no new run to a person who may not run the agent', () => {
    draw(view(), false);

    expect(screen.queryByRole('link', { name: 'New run' })).toBeNull();
  });
});
