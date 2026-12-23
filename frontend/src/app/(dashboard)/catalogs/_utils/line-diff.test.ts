import { describe, expect, it } from 'vitest';
import { diffLines } from './line-diff';

const lines = (n: number) => Array.from({ length: n }, (_, i) => `line ${i + 1}`);

describe('diffLines', () => {
  it('marks the removed and added lines and leaves out what is far from them', () => {
    const before = lines(20);
    const after = [...before];
    after[9] = 'line ten';

    expect(diffLines(before.join('\n'), after.join('\n'))).toEqual([
      { kind: 'skipped', count: 6 },
      ...before.slice(6, 9).map((text) => ({ kind: 'same', text })),
      { kind: 'removed', text: 'line 10' },
      { kind: 'added', text: 'line ten' },
      ...before.slice(10, 13).map((text) => ({ kind: 'same', text })),
      { kind: 'skipped', count: 7 },
    ]);
  });

  it('keeps the common lines around an insertion', () => {
    expect(diffLines('a\nc\n', 'a\nb\nc\n')).toEqual([
      { kind: 'same', text: 'a' },
      { kind: 'added', text: 'b' },
      { kind: 'same', text: 'c' },
    ]);
  });

  it('shows a whole file as added or removed', () => {
    expect(diffLines('', 'a\nb')).toEqual([
      { kind: 'added', text: 'a' },
      { kind: 'added', text: 'b' },
    ]);
    expect(diffLines('a', '')).toEqual([{ kind: 'removed', text: 'a' }]);
  });

  it('does not compare a middle too large to compare', () => {
    const before = lines(2500).join('\n');
    const after = lines(2500)
      .map((l) => `${l}!`)
      .join('\n');

    const out = diffLines(before, after);

    expect(out).toHaveLength(5000);
    expect(out[0]).toEqual({ kind: 'removed', text: 'line 1' });
    expect(out.at(-1)).toEqual({ kind: 'added', text: 'line 2500!' });
  });
});
