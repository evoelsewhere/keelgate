import { createElement, type ComponentProps } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { RunView } from '../_lib/run-view';
import { carriedDraft, forgetCarriedDraft } from '../../../../../chat/_lib/hand-over';
import { Composer } from './run-composer';

const context = vi.hoisted(() => ({
  canSteer: true,
  isStarting: false,
  refusedAsEnded: false,
  returned: null as unknown,
  addHumanMessage: vi.fn(),
  endRun: vi.fn(),
  isEnding: false,
}));

vi.mock('../_context/run-context', () => ({
  useRunContext: () => ({
    interruptRun: vi.fn(),
    isPending: false,
    stopError: null,
    ...context,
  }),
}));

// Outside of Next there is no router to navigate with, so a click stands for the navigation.
vi.mock('next/link', () => ({
  default: ({ onNavigate, ...props }: ComponentProps<'a'> & { onNavigate?: () => void }) =>
    createElement('a', { ...props, onClick: onNavigate }),
}));

const run = { agent: { name: 'Coder', slug: 'coder' }, queued: [] } as unknown as RunView;
const cancel = vi.fn();
const animate = vi.fn(() => ({ cancel }) as unknown as Animation);

function reducedMotion(matches: boolean) {
  vi.spyOn(window, 'matchMedia').mockImplementation(
    (query) => ({ matches, media: query }) as MediaQueryList,
  );
}

beforeEach(() => {
  animate.mockClear();
  cancel.mockClear();
  HTMLElement.prototype.animate = animate;
  // The frame's own place on the run page.
  vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue(
    new DOMRect(300, 700, 720, 150),
  );
});
afterEach(() => vi.restoreAllMocks());

describe('Composer states', () => {
  beforeEach(() => {
    context.canSteer = true;
    context.isStarting = false;
    context.refusedAsEnded = false;
    context.returned = null;
    context.addHumanMessage.mockClear();
    context.endRun.mockClear();
    context.isEnding = false;
  });

  it('takes a run out of the queue at once', async () => {
    render(<Composer run={{ ...run, state: 'pending' }} />);
    await userEvent.click(screen.getByRole('button', { name: 'End run' }));
    expect(context.endRun).toHaveBeenCalledOnce();
  });

  it.each(['starting', 'active', 'idle'] as const)(
    'asks before it ends a run that is %s, since its files go too',
    async (state) => {
      context.isStarting = state === 'starting';
      render(<Composer run={{ ...run, state }} />);
      await userEvent.click(screen.getByRole('button', { name: 'End run' }));
      const dialog = await screen.findByRole('dialog', { name: 'End this run?' });
      expect(context.endRun).not.toHaveBeenCalled();
      await userEvent.click(within(dialog).getByRole('button', { name: 'End run' }));
      expect(context.endRun).toHaveBeenCalledOnce();
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    },
  );

  it('ends a run once, and not one that has ended or that belongs to someone else', () => {
    context.isEnding = true;
    const { rerender } = render(<Composer run={{ ...run, state: 'idle' }} />);
    expect(screen.getByRole('button', { name: 'Ending…' })).toBeDisabled();
    context.isEnding = false;
    context.canSteer = false;
    rerender(<Composer run={{ ...run, state: 'idle' }} />);
    expect(screen.queryByRole('button', { name: 'End run' })).not.toBeInTheDocument();
    context.canSteer = true;
    rerender(<Composer run={{ ...run, state: 'completed' }} />);
    expect(screen.queryByRole('button', { name: 'End run' })).not.toBeInTheDocument();
  });

  it('says that a waiting run waits for a reply, and takes the focus on a wide screen', () => {
    render(<Composer run={{ ...run, state: 'idle' }} />);
    expect(screen.getByRole('status')).toHaveTextContent('Coder is waiting for your reply');
    const field = screen.getByRole('textbox', { name: 'Message Coder' });
    expect(field).toHaveAttribute('aria-placeholder', 'Reply to Coder');
    expect(field).toHaveFocus();
  });

  it('does not ask for a reply once another agent went on', () => {
    render(<Composer run={{ ...run, state: 'idle', handedTo: 'Scoper' }} />);
    expect(screen.getByRole('status')).toHaveTextContent('Handed on to Scoper.');
    expect(screen.getByRole('status')).not.toHaveTextContent('waiting');
  });

  it('says what a message does while the agent works', () => {
    render(<Composer run={{ ...run, state: 'active' }} />);
    expect(screen.getByRole('textbox')).toHaveAttribute(
      'aria-placeholder',
      'Message Coder. It reads this at its next step.',
    );
  });

  it('says that the sandbox is starting', () => {
    context.isStarting = true;
    render(<Composer run={{ ...run, state: 'starting' }} />);
    expect(screen.getByRole('status')).toHaveTextContent('Starting the sandbox');
    expect(screen.getByRole('textbox')).toHaveAttribute('aria-placeholder', 'Message Coder');
  });

  it('is off for a person who may not reply, and says why', () => {
    context.canSteer = false;
    render(<Composer run={{ ...run, state: 'idle' }} />);
    expect(screen.getByRole('textbox')).toHaveAttribute('aria-disabled', 'true');
    expect(screen.getByRole('textbox')).not.toHaveFocus();
    expect(screen.getByRole('status')).toHaveTextContent(
      'You do not have permission to message this run.',
    );
  });

  it('keeps a message the ended run refused, and offers a new run', () => {
    context.refusedAsEnded = true;
    context.returned = { draft: { text: 'One more thing', mentions: [] }, error: null };
    render(<Composer run={{ ...run, state: 'completed' }} />);
    expect(screen.getByRole('textbox')).toHaveTextContent('One more thing');
    expect(screen.getByRole('status')).toHaveTextContent('This run has ended.');
    expect(screen.getByRole('link', { name: 'New run' })).toHaveAttribute(
      'href',
      '/chat?agent=coder',
    );
    expect(screen.getByRole('button', { name: 'Send' })).toBeDisabled();
  });

  it('takes the message along to the new run', async () => {
    context.refusedAsEnded = true;
    context.returned = { draft: { text: 'One more thing', mentions: [] }, error: null };
    render(<Composer run={{ ...run, state: 'completed' }} />);
    await userEvent.click(screen.getByRole('link', { name: 'New run' }));
    expect(carriedDraft()?.text).toBe('One more thing');
    forgetCarriedDraft();
  });
});

describe('A message the API refused', () => {
  it('comes back from a run that ended before what was typed since', async () => {
    context.returned = null;
    const { rerender } = render(<Composer run={{ ...run, state: 'idle' }} />);
    const field = screen.getByRole('textbox', { name: 'Message Coder' });
    await userEvent.type(field, 'And the tests');
    context.returned = { draft: { text: 'One more thing', mentions: [] }, error: null };
    context.refusedAsEnded = true;
    rerender(<Composer run={{ ...run, state: 'idle' }} />);
    expect(field).toHaveTextContent('One more thing And the tests');
    context.returned = null;
    context.refusedAsEnded = false;
  });

  it('comes back with its tag marked, before what was typed since', () => {
    context.returned = null;
    const { rerender } = render(<Composer run={{ ...run, state: 'idle' }} />);
    context.returned = {
      draft: {
        text: 'Use @jira',
        mentions: [{ id: 'tool:jira', label: 'jira', start: 4, invalid: 'No access' }],
      },
      error: '“jira” cannot be tagged: No access.',
    };
    rerender(<Composer run={{ ...run, state: 'idle' }} />);
    const field = screen.getByRole('textbox', { name: 'Message Coder' });
    expect(field).toHaveTextContent('Use @jira');
    expect(field.querySelector('[data-invalid]')).not.toBeNull();
    expect(screen.getByRole('alert')).toHaveTextContent('cannot be tagged');
    context.returned = null;
  });
});

describe('Composer handed over from the chat page', () => {
  const from = new DOMRect(260, 300, 720, 130);

  it('moves from the chat composer’s left and bottom edges in 280 ms, and takes focus', () => {
    reducedMotion(false);
    render(<Composer run={run} enterFrom={from} />);
    expect(animate).toHaveBeenCalledTimes(1);
    expect(animate).toHaveBeenCalledWith(
      [
        { transform: 'translate(-40px, -420px)', width: '720px' },
        expect.objectContaining({ transform: 'none' }),
      ],
      expect.objectContaining({ duration: 280 }),
    );
    expect(screen.getByRole('textbox', { name: 'Message Coder' })).toHaveFocus();
  });

  it('cancels the move when it unmounts', () => {
    reducedMotion(false);
    const { unmount } = render(<Composer run={run} enterFrom={from} />);
    unmount();
    expect(cancel).toHaveBeenCalled();
  });

  it('takes its place with no movement under reduced motion', () => {
    reducedMotion(true);
    render(<Composer run={run} enterFrom={from} />);
    expect(animate).not.toHaveBeenCalled();
  });

  it('neither moves nor takes focus on a run opened directly', () => {
    reducedMotion(false);
    render(<Composer run={run} />);
    expect(animate).not.toHaveBeenCalled();
    expect(screen.getByRole('textbox', { name: 'Message Coder' })).not.toHaveFocus();
  });
});
