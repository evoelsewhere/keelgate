/** Tests for the thread while the agent works: what is drawn, and what stays when a word comes. */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { AgentElement, Turn } from '../_types';
import { entriesOf } from '../_lib/to-run-view';
import { rowsOf } from '../_lib/run-view';

const live = vi.hoisted(() => ({
  turns: [] as unknown[],
  isStreaming: true,
  run: null,
  draws: [] as string[],
}));
vi.mock('../_context/run-context', () => ({ useLiveTurns: () => ({ ...live }) }));
vi.mock('@keelgate/components', async (importOriginal) => {
  const real = await importOriginal<typeof import('@keelgate/components')>();
  return {
    ...real,
    InstructionsMarkdown: (props: { content: string; tail?: React.ReactNode }) => {
      live.draws.push(props.content);
      return <real.InstructionsMarkdown {...props} />;
    },
  };
});
import { RunThread } from './run-thread';

const START = 1_800_000_000_000;
const tool = (id: string, name: string, target: string, done = true): AgentElement => ({
  kind: 'tool',
  tool: {
    id,
    name,
    input: { file_path: target, command: target },
    status: done ? 'done' : 'running',
    result: done ? 'ok' : '',
    receivedAt: START,
    startedAt: START - 36 * 60_000,
    ...(done ? { endedAt: START - 36 * 60_000 + 3000 } : { live: true }),
  },
});
const say = (content: string): AgentElement => ({ kind: 'text', content });

const thread = (elements: AgentElement[]) => {
  live.turns = [{ type: 'agent', id: 'a-1', timestamp: '', elements } satisfies Turn];
  return <RunThread agentSlug="builder" />;
};

beforeEach(() => {
  vi.useFakeTimers({ shouldAdvanceTime: true, now: START });
  live.draws = [];
  live.isStreaming = true;
});
afterEach(() => vi.useRealTimers());

describe('RunThread', () => {
  it('draws only the paragraph a new word belongs to', () => {
    const first = say('Before the call.');
    const call = tool('t1', 'Bash', 'go test');
    const { rerender } = render(thread([first, call, say('Done one.\n\nNow the')]));
    live.draws = [];
    rerender(thread([first, call, say('Done one.\n\nNow the second')]));
    expect(live.draws).toEqual(['Now the second']);
  });

  it('puts the cursor right after the last word, in a paragraph and in a list', () => {
    const cursorIn = () => document.querySelector('.animate-pulse')?.parentElement?.textContent;
    const { rerender } = render(thread([say('One.\n\nNow the')]));
    expect(cursorIn()).toBe('Now the');
    rerender(thread([say('One.\n\n- a\n- bee')]));
    expect(cursorIn()).toBe('bee');
    live.isStreaming = false;
    rerender(thread([say('One.\n\n- a\n- bee')]));
    expect(document.querySelector('.animate-pulse')).toBeNull();
  });

  it('shows a thought while it lasts, and one line that opens to it after', async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    const thought = {
      kind: 'thinking' as const,
      content: 'Look at the callers.',
      startedAt: START,
      endedAt: START + 6000,
      since: START,
    };
    const { rerender } = render(thread([thought]));
    expect(screen.getByText('Thinking')).toBeVisible();
    expect(screen.getByText('Look at the callers.')).toBeVisible();
    act(() => vi.advanceTimersByTime(3000));
    expect(screen.getByText('3s')).toBeVisible();

    rerender(thread([thought, say('Now')]));
    expect(screen.queryByText('Look at the callers.')).toBeNull();
    await user.click(screen.getByRole('button', { name: 'Thought for 6s' }));
    expect(screen.getByText('Look at the callers.')).toBeVisible();
  });

  it('keeps reads on one line from the first one on', () => {
    const one = tool('r1', 'Read', '/w/a.go');
    const { rerender } = render(thread([tool('r1', 'Read', '/w/a.go', false)]));
    expect(screen.getByRole('button')).toHaveTextContent(/^Reading .*a\.go$/);
    rerender(thread([one]));
    expect(screen.getByRole('button')).toHaveTextContent(/^Read .*a\.go$/);
    rerender(thread([one, tool('r2', 'Read', '/w/b.go', false)]));
    expect(screen.getByRole('button')).toHaveTextContent(/^Read .*a\.go, reading .*b\.go$/);
    rerender(thread([one, tool('r2', 'Read', '/w/b.go')]));
    expect(screen.getByRole('button')).toHaveTextContent(/^Read 2 files$/);
  });

  it("counts a call it saw start on the reader's clock, not the server's", () => {
    render(thread([tool('t1', 'Bash', 'go test', false)]));
    act(() => vi.advanceTimersByTime(12_000));
    expect(screen.getByText('12s')).toBeVisible();
  });
});

describe('a thought among reads', () => {
  it('joins their line', () => {
    const turns: Turn[] = [
      {
        type: 'agent',
        id: 'a-1',
        timestamp: '',
        elements: [
          tool('r1', 'Read', '/w/a.go'),
          { kind: 'thinking', content: 'Hm.' },
          tool('r2', 'Read', '/w/b.go'),
        ],
      },
    ];
    expect(rowsOf(entriesOf(turns, null, false).entries)).toMatchObject([
      { type: 'quiet', steps: [{ kind: 'read' }, { kind: 'think' }, { kind: 'read' }] },
    ]);
  });
});
