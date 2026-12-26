import { describe, expect, it } from 'vitest';
import { acpCallOf } from './to-run-view';
import { formatSpan, rowsOf, type Entry } from './run-view';

const HOUR = 3_600_000;

describe('formatSpan', () => {
  it('reads in hours and minutes under two days', () => {
    expect(formatSpan(820)).toBe('820ms');
    expect(formatSpan(245_000)).toBe('4m 05s');
    expect(formatSpan(47 * HOUR + 59 * 60_000)).toBe('47h 59m');
  });

  it('reads in days from two days on', () => {
    expect(formatSpan(48 * HOUR)).toBe('2d 0h');
    expect(formatSpan(1662 * HOUR + 39 * 60_000)).toBe('69d 6h');
  });
});

describe('rowsOf', () => {
  const call = (id: string, name: string, input: Record<string, unknown>, parentId?: string) =>
    ({
      type: 'call',
      id,
      call: acpCallOf({ id, name, input, status: 'done', result: 'ok', parentId }),
    }) as unknown as Entry;

  it('puts the calls of a program below it, and those of a subagent and its program', () => {
    const rows = rowsOf([
      call('c1', 'run_code', { code: 'await read("a.txt")', description: 'Look around' }),
      call('c1/tp-1', 'read', { path: 'a.txt' }, 'c1'),
      call('c2', 'agent', { description: 'Check' }),
      call('a_1/c1', 'run_code', { code: 'await $`ls`' }, 'c2'),
      call('a_1/c1/tp-2', 'bash', { command: 'ls' }, 'a_1/c1'),
    ]);
    const shown = rows.map((r) =>
      r.type === 'step' ? [r.step.id, ...r.children.map((c) => c.id)] : [r.type],
    );
    expect(shown).toEqual([
      ['c1', 'c1/tp-1'],
      ['c2', 'a_1/c1', 'a_1/c1/tp-2'],
    ]);
    const program = rows[0]?.type === 'step' ? rows[0].step : undefined;
    expect(program?.target).toBe('Program Look around');
    expect(program?.command).toBe('await read("a.txt")');
  });

  it('ends on calls that name each other', () => {
    const rows = rowsOf([call('c1', 'bash', { command: 'ls' }), call('c1', 'read', {}, 'c1')]);
    expect(rows).toHaveLength(1);
  });
});
