import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import type { RunView } from '../_lib/run-view';
import { Composer } from './run-composer';

const context = vi.hoisted(() => ({
  canSteer: true,
  isStarting: false,
  closedDraft: null as string | null,
  addHumanMessage: vi.fn(),
}));

vi.mock('../_context/run-context', () => ({
  useRunContext: () => ({
    interruptRun: vi.fn(),
    isPending: false,
    stopError: null,
    ...context,
  }),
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
    context.closedDraft = null;
    context.addHumanMessage.mockClear();
  });

  it('says that a waiting run waits for a reply, and takes the focus on a wide screen', () => {
    render(<Composer run={{ ...run, state: 'idle' }} />);
    expect(screen.getByRole('status')).toHaveTextContent('Coder is waiting for your reply');
    const field = screen.getByRole('textbox', { name: 'Message Coder' });
    expect(field).toHaveAttribute('placeholder', 'Reply to Coder');
    expect(field).toHaveFocus();
  });

  it('says what a message does while the agent works', () => {
    render(<Composer run={{ ...run, state: 'active' }} />);
    expect(screen.getByRole('textbox')).toHaveAttribute(
      'placeholder',
      'Message Coder. It reads this at its next step.',
    );
  });

  it('says that the sandbox is starting', () => {
    context.isStarting = true;
    render(<Composer run={{ ...run, state: 'starting' }} />);
    expect(screen.getByRole('status')).toHaveTextContent('Starting the sandbox');
    expect(screen.getByRole('textbox')).toHaveAttribute('placeholder', 'Message Coder');
  });

  it('is off for a person who may not reply, and says why', () => {
    context.canSteer = false;
    render(<Composer run={{ ...run, state: 'idle' }} />);
    expect(screen.getByRole('textbox')).toBeDisabled();
    expect(screen.getByRole('textbox')).not.toHaveFocus();
    expect(screen.getByRole('status')).toHaveTextContent(
      'You do not have permission to message this run.',
    );
  });

  it('keeps a message the ended run refused, and offers a new run', () => {
    context.closedDraft = 'One more thing';
    render(<Composer run={{ ...run, state: 'completed' }} />);
    expect(screen.getByRole('textbox')).toHaveValue('One more thing');
    expect(screen.getByRole('status')).toHaveTextContent('This run has ended.');
    expect(screen.getByRole('link', { name: 'New run' })).toHaveAttribute(
      'href',
      '/chat?agent=coder',
    );
    expect(screen.getByRole('button', { name: 'Send' })).toBeDisabled();
  });
});

describe('Composer handed over from the chat page', () => {
  const from = new DOMRect(260, 300, 720, 130);

  it('moves from the chat composer’s left and bottom edges in 280 ms, and takes focus', () => {
    reducedMotion(false);
    render(<Composer run={run} enterFrom={from} />);
    expect(animate).toHaveBeenCalledTimes(1);
    expect(animate).toHaveBeenCalledWith(
      [{ transform: 'translate(-40px, -420px)' }, { transform: 'none' }],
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
