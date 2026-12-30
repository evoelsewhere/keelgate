import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import type { RunView } from '../_lib/run-view';
import { RunActions } from './run-actions';
import { RunOutcome } from './run-outcome';

const push = vi.fn();
vi.mock('next/navigation', () => ({ useRouter: () => ({ push }) }));

const view = (over: Partial<RunView> = {}): RunView =>
  ({
    id: 'run-1',
    agent: { name: 'Code reviewer', slug: 'code-reviewer' },
    state: 'completed',
    durationMs: 132_000,
    spend: { usd: 0.07 },
    entries: [],
    ...over,
  }) as RunView;

const MAY = { run: true, again: true };
const say = (run: RunView, { answered = false, may = MAY, canRaiseBudget = true } = {}) =>
  render(<RunOutcome run={run} answered={answered} may={may} canRaiseBudget={canRaiseBudget} />);
const draw = (run: RunView, may = true) =>
  render(<RunActions run={run} may={{ run: may, again: may }} />);

describe('RunOutcome', () => {
  it('leaves a run with an answer to the answer, and says when there is none', () => {
    expect(say(view(), { answered: true }).container).toBeEmptyDOMElement();
    say(view());
    expect(screen.getByText('The agent ended without a last message')).toBeInTheDocument();
  });

  it('says why a run failed, in the words the run recorded last, and what to do', () => {
    const failed = view({
      state: 'failed',
      entries: [
        { type: 'notice', id: 'n1', text: 'An earlier error', tone: 'error' },
        {
          type: 'notice',
          id: 'n2',
          text: 'The model did not answer.',
          tone: 'error',
          detail: '502',
        },
      ],
    });
    const { container } = say(failed);
    expect(container).toHaveTextContent('This run failed');
    expect(container).toHaveTextContent('The model did not answer.502');
    expect(container).toHaveTextContent('Run it again');
    expect(container).not.toHaveTextContent('An earlier error');
  });

  it('offers nothing to a person who may start nothing', () => {
    const { container } = say(view({ state: 'failed' }), { may: { run: false, again: false } });
    expect(container).toHaveTextContent('No reason was recorded.');
    expect(container).not.toHaveTextContent(/Run it again|new run/);
  });

  it('points to no activity of a run whose record was deleted', () => {
    const recordDeleted = { at: '2026-12-20T03:10:00Z', keptDays: 30 };
    expect(say(view({ recordDeleted })).container).toBeEmptyDOMElement();
    const { container } = say(view({ state: 'terminated', recordDeleted }));
    expect(container).toHaveTextContent('Start a new run to go on with the work.');
    expect(container).not.toHaveTextContent('Activity');
  });

  it('says that a run was stopped', () => {
    say(view({ state: 'terminated' }));
    expect(screen.getByText('This run was stopped before it was done')).toBeInTheDocument();
  });

  it('keeps the reason, the limit and the reset of a spent budget', () => {
    const spent = view({
      state: 'budget_exhausted',
      budgetStop: { whose: 'the agent budget', limitUsd: 5, resets: 'on 1 January' },
    });
    const { container, unmount } = say(spent);
    expect(screen.getByText('Stopped: the agent budget of $5.00 is spent')).toBeInTheDocument();
    expect(container.textContent).toContain(
      'Model calls were refused. The budget resets on 1 January.',
    );
    expect(container.textContent).not.toContain('$0.07');
    expect(screen.getByRole('link', { name: 'Raise budget' })).toBeInTheDocument();
    unmount();
    say(spent, { canRaiseBudget: false });
    expect(screen.queryByRole('link', { name: 'Raise budget' })).toBeNull();
    expect(screen.getByText(/Someone who may change budgets can raise it/)).toBeInTheDocument();
  });
});

describe('RunActions', () => {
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

  it('offers nothing while the run is not over', () => {
    expect(draw(view({ state: 'idle' })).container).toBeEmptyDOMElement();
  });
});

describe('RunActions of a failed run', () => {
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
