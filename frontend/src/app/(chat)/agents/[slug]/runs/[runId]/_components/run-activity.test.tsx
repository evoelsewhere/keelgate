/** Tests for the Activity tab: its lines while the agent works, its groups, filters and search. */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { AgentElement, Turn } from '../_types';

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
import type { Filter } from '../_lib/run-activity';
import { RunActivity } from './run-activity';

const START = 1_800_000_000_000;
const onFilter = vi.fn();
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

const thread = (elements: AgentElement[], filter: Filter = 'all', unfolded = true) => {
  live.turns = [{ type: 'agent', id: 'a-1', timestamp: '', elements } satisfies Turn];
  return <RunActivity filter={filter} onFilter={onFilter} unfolded={unfolded} />;
};

beforeEach(() => {
  vi.useFakeTimers({ shouldAdvanceTime: true, now: START });
  live.draws = [];
  live.isStreaming = true;
});
afterEach(() => vi.useRealTimers());

describe('RunActivity while the agent works', () => {
  it('draws only the paragraph a new word belongs to', () => {
    const first = say('Before the call.');
    const call = tool('t1', 'Bash', 'go test');
    const { rerender } = render(thread([first, call, say('Done one.\n\nNow the')]));
    live.draws = [];
    rerender(thread([first, call, say('Done one.\n\nNow the second')]));
    expect(live.draws).toEqual(['Now the second']);
  });

  it('puts the cursor right after the last word, in a paragraph and in a list', () => {
    const cursorIn = () =>
      [...document.querySelectorAll('.animate-pulse')].at(-1)?.parentElement?.textContent;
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
    await user.click(screen.getByRole('button', { name: /Thought for 6s/ }));
    expect(screen.getByText('Look at the callers.')).toBeVisible();
  });

  it('gives each read a line of its own, which stays when the next one comes', () => {
    const one = tool('r1', 'Read', '/w/a.go');
    const { rerender } = render(thread([tool('r1', 'Read', '/w/a.go', false)]));
    expect(screen.getByText('a.go')).toBeVisible();
    expect(screen.getByRole('img', { name: 'Reading' })).toBeInTheDocument();
    rerender(thread([one, tool('r2', 'Read', '/w/b.go', false)]));
    expect(screen.getByRole('button', { name: /Read a\.go/ })).toBeVisible();
    expect(screen.getByRole('img', { name: 'Reading' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /^2 calls/ })).toBeVisible();
  });

  it("counts a call it saw start on the reader's clock, not the server's", () => {
    render(thread([tool('t1', 'Bash', 'go test', false)]));
    act(() => vi.advanceTimersByTime(12_000));
    expect(screen.getByText('12s')).toBeVisible();
  });
});

const failed = (id: string, command: string, result: string): AgentElement => ({
  kind: 'tool',
  tool: {
    id,
    name: 'Bash',
    input: { command },
    status: 'error',
    result,
    startedAt: START,
    endedAt: START + 120_000,
  },
});

describe('RunActivity groups', () => {
  const WORK = [
    say('Read the callers.'),
    tool('r1', 'Read', '/w/a.go'),
    { kind: 'thinking' as const, content: 'Hm.', startedAt: START, endedAt: START },
    tool('r2', 'Read', '/w/b.go'),
    say('Then I test.'),
    failed('t1', 'go test ./x', 'Exit code 1\nFAIL'),
    failed('t2', 'go build ./...', 'Command timed out after 2m 0.0s'),
  ];

  it('titles a group with the words before it, and counts its calls and problems', () => {
    live.isStreaming = false;
    render(thread(WORK));
    // The thought between the reads is a line, not a call.
    expect(screen.getByRole('heading', { name: /Read the callers\. 2 calls/ })).toBeVisible();
    expect(
      screen.getByRole('heading', { name: /Then I test\. 2 calls, 2 problems/ }),
    ).toBeVisible();
    expect(screen.getByRole('button', { name: /go test \.\/x exit 1 2m 00s/ })).toBeVisible();
    expect(screen.getByRole('button', { name: /go build \.\/\.\.\. out of time/ })).toBeVisible();
  });

  it('folds and unfolds a group, and opens a call to all of it', async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    live.isStreaming = false;
    render(thread(WORK));
    const group = screen.getByRole('button', { name: /Then I test/ });
    expect(group).toHaveAttribute('aria-expanded', 'true');
    await user.click(screen.getByRole('button', { name: /go test/ }));
    expect(screen.getByRole('group', { name: 'The whole call' })).toHaveTextContent('FAIL');
    await user.click(group);
    expect(screen.queryByRole('button', { name: /go test/ })).toBeNull();
    await user.click(screen.getByRole('button', { name: 'Fold all' }));
    expect(screen.queryByRole('button', { name: /a\.go/ })).toBeNull();
    await user.click(screen.getByRole('button', { name: 'Unfold all' }));
    expect(screen.getByRole('button', { name: /go test/ })).toBeVisible();
  });

  it('starts a long run that is over with its groups folded', () => {
    live.isStreaming = false;
    const many = Array.from({ length: 50 }, (_, i) => tool(`t${i}`, 'Bash', `make step-${i}`));
    render(thread([say('All of it.'), ...many], 'all', false));
    expect(screen.getByRole('button', { name: /All of it\. 50 calls/ })).toHaveAttribute(
      'aria-expanded',
      'false',
    );
    expect(screen.queryByText(/step-1/)).toBeNull();
  });
});

describe('RunActivity filters', () => {
  const WORK = [
    say('First I look.'),
    tool('r1', 'Read', '/w/a.go'),
    tool('t1', 'Bash', 'go vet'),
    failed('t2', 'go test', 'Exit code 1\nno pricing for the model'),
    say('It is done.'),
  ];

  it('says how many each filter has and which is on', async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    live.isStreaming = false;
    render(thread(WORK));
    const filters = within(screen.getByRole('group', { name: 'Show' }));
    expect(filters.getAllByRole('button').map((b) => b.textContent)).toEqual([
      'All3',
      'Edits0',
      'Commands2',
      'Problems1',
      'Messages2',
    ]);
    expect(filters.getByRole('button', { name: /All/ })).toHaveAttribute('aria-pressed', 'true');
    await user.click(filters.getByRole('button', { name: /Problems/ }));
    expect(onFilter).toHaveBeenCalledWith('problems');
  });

  it('leaves the calls that match, open, with what the group holds in all', () => {
    live.isStreaming = false;
    render(thread(WORK, 'problems', false));
    expect(
      screen.getByRole('button', { name: /First I look\. 1 of 3 calls, 1 problem/ }),
    ).toBeVisible();
    expect(screen.getByRole('button', { name: /go test/ })).toBeVisible();
    expect(screen.queryByText(/a\.go/)).toBeNull();
    expect(screen.queryByText('It is done.')).toBeNull();
  });

  it('shows what was said without the calls between', () => {
    live.isStreaming = false;
    render(thread(WORK, 'messages'));
    expect(screen.getByText('First I look.')).toBeVisible();
    expect(screen.getByText('It is done.')).toBeVisible();
    expect(screen.queryByRole('button', { name: /go test/ })).toBeNull();
  });

  it('finds a call by its output, says how much it found, and lets go on Escape', async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    live.isStreaming = false;
    render(thread(WORK));
    const field = screen.getByRole('searchbox', { name: 'Find in this run' });
    await user.type(field, 'PRICING');
    expect(await screen.findByText('1 line found')).toBeVisible();
    expect(screen.getByRole('button', { name: /go test/ })).toBeVisible();
    expect(screen.queryByRole('button', { name: /go vet/ })).toBeNull();
    await user.type(field, ' of nothing');
    expect(await screen.findByText('Nothing in this run matches.')).toBeVisible();
    await user.type(field, '{Escape}');
    expect(field).toHaveValue('');
    expect(screen.getByRole('button', { name: /go vet/ })).toBeVisible();
  });

  it('follows a run at work with a filter on: only what matches comes in', () => {
    const { rerender } = render(thread(WORK.slice(0, 3), 'commands'));
    expect(screen.getByRole('button', { name: /go vet/ })).toBeVisible();
    rerender(
      thread(
        [...WORK.slice(0, 3), tool('r9', 'Read', '/w/z.go'), tool('t9', 'Bash', 'make')],
        'commands',
      ),
    );
    expect(screen.getByText('make')).toBeVisible();
    expect(screen.queryByText('z.go')).toBeNull();
  });
});
