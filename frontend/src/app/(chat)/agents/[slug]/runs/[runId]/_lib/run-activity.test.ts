/** How a run's entries become groups, files and a result. */
import { describe, expect, it } from 'vitest';
import {
  answerOf,
  blocksOf,
  changedFiles,
  countsOf,
  factsOf,
  filterBlocks,
  lastError,
  problemOf,
  titleOf,
  type Block,
} from './run-activity';
import { acpCallOf } from './to-run-view';
import { stepOf, type AcpToolCall, type Entry, type Plan } from './run-view';

const call = (id: string, over: Partial<AcpToolCall> = {}): Entry => ({
  type: 'call',
  id,
  call: {
    id,
    kind: 'execute',
    title: '',
    status: 'completed',
    rawInput: { command: `make ${id}` },
    ...over,
  },
});
const think = (id: string): Entry => call(id, { kind: 'think', rawInput: {}, output: 'Hm.' });
const text = (id: string, words = `Words ${id}.`): Entry => ({ type: 'text', id, text: words });
const message = (id: string): Entry => ({
  type: 'message',
  id,
  time: '09:00',
  author: { kind: 'person', name: 'Ada' },
  text: `Message ${id}`,
});
const plan = (id: string, ...items: [string, Plan['items'][number]['status']][]): Entry => ({
  type: 'plan',
  id,
  plan: { items: items.map(([t, status]) => ({ text: t, status })) },
});
const edit = (id: string, path: string, over: Partial<AcpToolCall> = {}): Entry =>
  call(id, {
    kind: 'edit',
    rawInput: { path },
    diffs: [{ path, oldText: 'a', newText: 'a\nb' }],
    ...over,
  });

/** The blocks in short: a group as its title and lines, anything else as its id. */
const shape = (blocks: Block[]) =>
  blocks.map((b) =>
    b.type === 'group'
      ? [b.title, ...b.lines.map((l) => ('step' in l ? l.step.id : l.entry.id))]
      : b.type === 'message'
        ? b.entry.id
        : 'step' in b.line
          ? b.line.step.id
          : b.line.entry.id,
  );

describe('blocksOf', () => {
  it('puts calls under the one item the plan is at', () => {
    const got = blocksOf([
      plan('p1', ['Read', 'active'], ['Fix', 'pending']),
      call('a'),
      text('t1'),
      call('b'),
      plan('p2', ['Read', 'active'], ['Fix', 'pending']),
      call('c'),
      plan('p3', ['Read', 'done'], ['Fix', 'active']),
      call('d'),
    ]);
    expect(shape(got)).toEqual([
      ['Read', 'a', 't1', 'b', 'c'],
      ['Fix', 'd'],
    ]);
  });

  it('does not guess when the plan is at no item or at several', () => {
    const got = blocksOf([
      plan('p1', ['Read', 'active'], ['Fix', 'active']),
      call('a'),
      plan('p2', ['Read', 'active'], ['Fix', 'pending']),
      call('b'),
      plan('p3', ['Read', 'done'], ['Fix', 'done']),
      call('c'),
    ]);
    expect(shape(got)).toEqual([
      [null, 'a'],
      ['Read', 'b'],
      [null, 'c'],
    ]);
  });

  it("opens a group with the agent's words, and leaves words that no call follows alone", () => {
    const got = blocksOf([
      text('t1'),
      think('h'),
      call('a'),
      text('t2'),
      text('t3'),
      call('b'),
      text('t4'),
    ]);
    expect(shape(got)).toEqual([['Words t1.', 'h', 'a'], 't2', ['Words t3.', 'b'], 't4']);
  });

  it('keeps messages and errors out of the groups, and the plan goes on after them', () => {
    const got = blocksOf([
      plan('p1', ['Read', 'active']),
      call('a'),
      message('m'),
      call('b'),
      { type: 'notice', id: 'n', text: 'Paused' },
      { type: 'notice', id: 'e', text: 'Lost', tone: 'error' },
      call('c'),
    ]);
    expect(shape(got)).toEqual([['Read', 'a'], 'm', ['Read', 'b', 'n'], 'e', ['Read', 'c']]);
  });

  it('puts the calls of a subagent, however deep, inside the call that started it', () => {
    const got = blocksOf([
      call('s', { meta: { toolName: 'Task' } }),
      call('x', { meta: { parentId: 's' } }),
      call('y', { meta: { parentId: 'x' }, status: 'failed' }),
      call('z', { meta: { parentId: 'gone' } }),
    ]);
    expect(shape(got)).toEqual([[null, 's', 'z']]);
    const [group] = got;
    if (group?.type !== 'group' || group.lines[0]?.type !== 'call') throw new Error('no group');
    expect(group.lines[0].nested.map((s) => s.id)).toEqual(['x', 'y']);
    expect(factsOf(group.lines)).toMatchObject({ calls: 4, problems: 1 });
  });

  it('shows words that a title cuts, without saying the title twice', () => {
    const long =
      'I read the callers of the cache before I touch it. There are three, and one of them holds a lock while it reads.';
    const [group] = blocksOf([text('t', long), call('a')]);
    expect(group).toMatchObject({
      title: 'I read the callers of the cache before I touch it.',
      said: 'There are three, and one of them holds a lock while it reads.',
    });
    expect(blocksOf([text('t', 'Now **the fix**'), call('a')])[0]).toMatchObject({
      title: 'Now the fix',
      said: '',
    });
  });
});

describe('titleOf', () => {
  it.each([
    ['## Plan\n\nmore', 'Plan'],
    ['- See [the issue](https://x.dev) in `a.go`', 'See the issue in a.go'],
    ['```go\ncode\n```', 'code'],
    ['', ''],
  ])('reads %j as %j', (from, to) => expect(titleOf(from)).toBe(to));
});

describe('problemOf', () => {
  const failed = (output: string, over: Partial<AcpToolCall> = {}) =>
    problemOf(
      stepOf({
        id: 'a',
        kind: 'execute',
        title: 'make',
        status: 'failed',
        output,
        ...over,
      }),
    );

  it.each([
    ['Exit code 143\nCommand timed out after 2m 0.0s'],
    ['some output\n\nCommand timed out after 120s'],
    ['command timed out after 1000 milliseconds'],
  ])('knows a command that ran out of time: %j', (output) =>
    expect(failed(output)).toEqual({ kind: 'time', words: 'out of time' }),
  );

  it('does not take a mention in the output for it', () => {
    const output = 'one\ntwo\nlog: command timed out\nthree\nExit code 1';
    expect(failed(output, { exitCode: 1 })).toEqual({ kind: 'failed', words: 'exit 1' });
  });

  it('says what policy blocked, and nothing about a call that went well', () => {
    const policy = { allowed: false, scope: '', reason: 'Blocked x.dev' };
    expect(failed('', { policy })).toEqual({ kind: 'denied', words: 'Blocked x.dev' });
    expect(failed('ok', { status: 'completed' })).toBeNull();
  });
});

describe('countsOf and filterBlocks', () => {
  const ENTRIES = [
    message('m'),
    text('t1', 'I look first.'),
    call('a', { output: 'all good' }),
    think('h'),
    call('s', { kind: 'other', title: 'Subagent', rawInput: {}, meta: { toolName: 'Task' } }),
    call('x', { meta: { parentId: 's' }, status: 'failed', output: 'no pricing' }),
    edit('e', 'a.go'),
    text('t2', 'Done with the pricing.'),
  ];
  const blocks = blocksOf(ENTRIES);

  it('counts each call once, those of subagents too, and no thought', () => {
    expect(countsOf(ENTRIES)).toEqual({ all: 4, edits: 1, commands: 2, problems: 1, messages: 3 });
  });

  it.each([
    ['edits', '', [['I look first.', 'e']]],
    ['commands', '', [['I look first.', 'a', 'x']]],
    ['problems', '', [['I look first.', 'x']]],
    ['messages', '', ['m', 't1', 't2']],
    ['all', 'PRICING', [['I look first.', 'x'], 't2']],
    ['commands', 'good', [['I look first.', 'a']]],
    ['all', 'look first', [['I look first.']]],
    ['edits', 'pricing', []],
  ] as const)('leaves for %s and %j', (filter, search, left) => {
    expect(shape(filterBlocks(blocks, filter, search))).toEqual(left);
  });

  it('hands the blocks on as they are when nothing narrows them', () => {
    expect(filterBlocks(blocks, 'all', ' ')).toBe(blocks);
  });
});

describe('changedFiles', () => {
  it('has each file once with its edits in order, and none of a failed edit', () => {
    const files = changedFiles([
      edit('1', '/workspaces/r/a.go'),
      edit('2', 'b.go', { status: 'failed' }),
      edit('3', 'a.go'),
      call('4', {
        kind: 'edit',
        rawInput: {},
        changes: [
          { path: 'new.go', kind: 'add' },
          { path: 'a.go', kind: 'update' },
        ],
      }),
    ]);
    expect(files.map((f) => [f.path, f.added, f.removed, f.edits.length, f.change])).toEqual([
      ['a.go', 2, 0, 3, undefined],
      ['new.go', 0, 0, 1, 'add'],
    ]);
    expect(files[0]?.edits[2]?.lines).toBeNull();
  });
});

describe('answerOf', () => {
  it('is the last words when nothing was done after them', () => {
    expect(answerOf([text('a'), call('c'), text('b'), think('h')])).toEqual({
      text: 'Words b.',
      final: true,
    });
    expect(answerOf([text('a'), call('c')])).toEqual({ text: 'Words a.', final: false });
    expect(answerOf([text('a'), message('m')])).toMatchObject({ final: false });
    expect(answerOf([call('c')])).toBeNull();
  });
});

describe('lastError', () => {
  it('is the last one, with its detail', () => {
    const error = (id: string, detail?: string): Entry => ({
      type: 'notice',
      id,
      text: `Error ${id}`,
      tone: 'error',
      ...(detail && { detail }),
    });
    expect(lastError([error('1'), error('2', 'why'), text('t')])).toEqual({
      text: 'Error 2',
      detail: 'why',
    });
    expect(lastError([{ type: 'notice', id: 'n', text: 'Paused' }])).toBeNull();
  });
});

describe('a program of Evo', () => {
  const tool = (id: string, name: string, input: Record<string, unknown>, parentId?: string) =>
    ({
      type: 'call',
      id,
      call: acpCallOf({ id, name, input, status: 'done', result: 'ok', parentId }),
    }) as unknown as Entry;

  it('has its calls inside it, and those of a program that a subagent ran inside the subagent', () => {
    const [group] = blocksOf([
      tool('c1', 'run_code', { code: 'await read("a.txt")', description: 'Look around' }),
      tool('c1/tp-1', 'read', { path: 'a.txt' }, 'c1'),
      tool('c2', 'agent', { description: 'Check' }),
      tool('a_1/c1', 'run_code', { code: 'await $`ls`' }, 'c2'),
      tool('a_1/c1/tp-2', 'bash', { command: 'ls' }, 'a_1/c1'),
    ]);
    const lines = group?.type === 'group' ? group.lines : [];
    const inside = lines.map((l) =>
      l.type === 'call' ? [l.step.id, ...l.nested.map((s) => s.id)] : [],
    );
    expect(inside).toEqual([
      ['c1', 'c1/tp-1'],
      ['c2', 'a_1/c1', 'a_1/c1/tp-2'],
    ]);
    const program = lines[0]?.type === 'call' ? lines[0].step : undefined;
    expect(program?.target).toBe('Program Look around');
    expect(program?.command).toBe('await read("a.txt")');
  });
});
