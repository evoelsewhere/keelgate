import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import type { RunView } from '../_lib/run-view';
import { EndLine } from './run-end-line';

vi.mock('../_lib/run-layout', () => ({ useRunLayout: () => 'desktop' }));

const push = vi.fn();
vi.mock('next/navigation', () => ({ useRouter: () => ({ push }) }));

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
  render(<EndLine run={run} canRaiseBudget canRun={canRun} canRunAgain={canRun} />);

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

describe('EndLine of a failed run', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    push.mockReset();
  });
  const press = () => fireEvent.click(screen.getByRole('button', { name: 'Run again' }));

  it('runs it again once, however often it is pressed, and opens the new run', async () => {
    const fetch = vi.fn(async () => Response.json({ data: { id: 'run-2' } }, { status: 201 }));
    vi.stubGlobal('fetch', fetch);
    draw(view({ state: 'failed' }));

    press();
    const busy = screen.getByRole('button', { name: 'Starting' });
    expect(busy).toBeDisabled();
    fireEvent.click(busy);

    await waitFor(() => expect(push).toHaveBeenCalledWith('/agents/code-reviewer/runs/run-2'));
    expect(fetch).toHaveBeenCalledOnce();
    expect(fetch).toHaveBeenCalledWith('/api/agents/runs/run-1/run-again', { method: 'POST' });
  });

  it('says why it was refused and can be pressed again', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        Response.json({ message: 'mention run "other": not found' }, { status: 400 }),
      ),
    );
    draw(view({ state: 'failed' }));

    press();

    expect(await screen.findByRole('alert')).toHaveTextContent('Mention run "other": not found');
    expect(screen.getByRole('button', { name: 'Run again' })).toBeEnabled();
    expect(push).not.toHaveBeenCalled();
  });

  it('is offered for a failed run only, and to whoever may start it', () => {
    const { unmount } = draw(view({ state: 'terminated' }));
    expect(screen.queryByRole('button', { name: 'Run again' })).toBeNull();
    unmount();

    draw(view({ state: 'failed' }), false);
    expect(screen.queryByRole('button', { name: 'Run again' })).toBeNull();
  });
});
