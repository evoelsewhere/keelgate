import { describe, expect, it } from 'vitest';
import {
  crosses,
  layoutFlow,
  overlaps,
  pathOf,
  segmentsOf,
  wrap,
  type FlowInput,
  type FlowLayout,
  type LayoutEdge,
} from './flow-layout';

type Row = string[];

/** Steps by lane, and edges as "a>b", "a<b" for a return from b to a, with a note after a colon. */
function flow(lanes: Row[], edges: string[], starts: string[] = []): FlowInput {
  const startIds = new Set(starts);
  return {
    lanes: lanes.map((_, i) => (lanes.length > 1 ? `Lane number ${i + 1}` : '')),
    starts: starts.map((id) => ({ id, title: `Start ${id}`, lines: ['from outside'] })),
    steps: lanes.flatMap((row, lane) =>
      row.map((id) => ({ id, title: `Step ${id}`, lines: ['An agent'], lane })),
    ),
    edges: edges.map((text): LayoutEdge => {
      const [way = '', note] = text.split(':');
      const back = way.includes('<');
      const [a = '', b = ''] = way.split(back ? '<' : '>');
      const [from, to] = back ? [b, a] : [a, b];
      const kind = back ? 'back' : startIds.has(from) ? 'start' : 'next';
      return { id: text, from, to, kind, note };
    }),
  };
}

const names = (n: number, prefix = 's') => Array.from({ length: n }, (_, i) => `${prefix}${i}`);
const chain = (ids: string[]) => ids.slice(1).map((id, i) => `${ids[i]}>${id}`);

const FACTORY = flow(
  [
    ['spec', 'spec-check', 'spec-review'],
    ['build', 'build-check', 'qa', 'review'],
    ['talk', 'watch', 'person'],
  ],
  [
    'assigned>spec',
    'assigned>build:a bug, or small',
    'new>spec',
    'new>build:a bug, or small',
    'asked>build-check',
    'comment>talk',
    'hour>watch',
    'spec>spec-check',
    'spec-check>spec-review',
    'spec-review>build:spec approved',
    'build>build-check',
    'build-check>qa',
    'qa>review',
    'review>person:accepted',
    'watch>person:asks',
    'spec<spec-check:fails, twice at most',
    'spec<spec-review:fails, twice at most',
    'build<build-check:fails, twice at most',
    'build<qa:fails, twice at most',
    'build<review:fails, twice at most',
  ],
  ['assigned', 'new', 'asked', 'comment', 'hour'],
);

/** Reproducible numbers from 0 to 1. */
function random(seed: number) {
  let n = seed;
  return () => {
    n = (n * 1103515245 + 12345) % 2147483648;
    return n / 2147483648;
  };
}

/** A flow of any shape: 1 to 20 steps in up to 4 lanes, with skips, returns, notes and starts. */
function anyFlow(seed: number): FlowInput {
  const next = random(seed);
  const pick = (n: number) => Math.floor(next() * n);
  const ids = names(1 + pick(20));
  const lanes: Row[] = Array.from({ length: 1 + pick(4) }, () => []);
  for (const id of ids) lanes[pick(lanes.length)]!.push(id);
  const edges = new Set<string>();
  const note = () =>
    pick(3) === 0 ? `:${['accepted', 'fails, twice at most', 'x'][pick(3)]}` : '';
  ids.slice(1).forEach((id, i) => edges.add(`${ids[pick(3) ? i : pick(i + 1)]}>${id}${note()}`));
  for (let i = 0; i < ids.length / 3; i++) {
    const to = pick(ids.length);
    const from = pick(ids.length);
    if (to < from) edges.add(`${ids[to]}<${ids[from]}${note()}`);
  }
  const starts = names(pick(6), 't');
  for (const s of starts) edges.add(`${s}>${ids[pick(ids.length)]}${note()}`);
  return flow(lanes, [...edges], starts);
}

/** Everything that would make the picture hard to read. */
function faults(l: FlowLayout): string[] {
  const out: string[] = [];
  const nodeOf = new Map(l.nodes.map((n) => [n.id, n]));
  const page = { x: 0, y: 0, w: l.width, h: l.height };
  const inside = (b: { x: number; y: number; w: number; h: number }) =>
    b.x >= -0.5 && b.y >= -0.5 && b.x + b.w <= page.w + 0.5 && b.y + b.h <= page.h + 0.5;
  l.nodes.forEach((a, i) => {
    if (!inside(a)) out.push(`${a.id} is outside`);
    for (const b of l.nodes.slice(i + 1)) {
      if (overlaps(a, b, 8)) out.push(`${a.id} is on ${b.id}`);
    }
  });
  const titles = l.lanes.flatMap((lane) => lane.title ?? []);
  for (const e of l.edges) {
    const [from, to] = [nodeOf.get(e.from)!, nodeOf.get(e.to)!];
    for (const s of segmentsOf(e.points)) {
      if (s[0].x !== s[1].x && Math.abs(s[0].y - s[1].y) > 0.01) out.push(`${e.id} is slanted`);
      for (const n of l.nodes) if (crosses(s, n, 0.5)) out.push(`${e.id} runs through ${n.id}`);
      for (const t of titles)
        if (crosses(s, t)) out.push(`${e.id} runs through the name ${t.text}`);
    }
    const [first, last] = [e.points[0]!, e.points.at(-1)!];
    if (!overlaps({ ...first, w: 0.1, h: 0.1 }, from, 0.2)) out.push(`${e.id} does not leave`);
    if (!overlaps({ ...last, w: 0.1, h: 0.1 }, to, 0.2)) out.push(`${e.id} does not arrive`);
  }
  l.notes.forEach((a, i) => {
    if (!inside(a)) out.push(`the note ${a.text} is outside`);
    for (const n of l.nodes) if (overlaps(a, n)) out.push(`the note ${a.text} is on ${n.id}`);
    for (const t of titles) if (overlaps(a, t)) out.push(`the note ${a.text} is on ${t.text}`);
    for (const b of l.notes.slice(i + 1)) if (overlaps(a, b)) out.push(`${a.text} is on ${b.text}`);
  });
  return out;
}

/** Lines that lie on each other, so that one of them cannot be seen. */
function hiddenLines(l: FlowLayout): string[] {
  const out: string[] = [];
  l.edges.forEach((a, i) => {
    for (const b of l.edges.slice(i + 1)) {
      // Lines from one node leave together, and lines into one arrive together.
      if (a.kind === 'next' && b.kind === 'next' && (a.from === b.from || a.to === b.to)) continue;
      for (const [p, q] of segmentsOf(a.drawn)) {
        for (const [r, s] of segmentsOf(b.drawn)) {
          const upright = p.x === q.x && r.x === s.x && Math.abs(p.x - r.x) < 1;
          const level = p.y === q.y && r.y === s.y && Math.abs(p.y - r.y) < 1;
          if (!upright && !level) continue;
          const axis = upright ? 'y' : 'x';
          const shared =
            Math.min(Math.max(p[axis], q[axis]), Math.max(r[axis], s[axis])) -
            Math.max(Math.min(p[axis], q[axis]), Math.min(r[axis], s[axis]));
          if (shared > 1) out.push(`${a.id} and ${b.id} share ${Math.round(shared)} px`);
        }
      }
    }
  });
  return out;
}

const SHAPES: Record<string, FlowInput> = {
  'one step': flow([['a']], []),
  'one step and its start': flow([['a']], ['t>a'], ['t']),
  'a whole factory': FACTORY,
  'twenty steps in a row': flow([names(20)], [...chain(names(20)), 's3<s9:fails', 's9<s19']),
  'a step that skips others': flow([['a', 'b', 'c', 'd']], ['a>b', 'a>d:small', 'b>c', 'c>d']),
  'one under the other': flow([['a'], ['b'], ['c']], ['a>b:goes on', 'b>c', 'a<c:again']),
  'steps that nothing joins': flow([names(5)], []),
  'a start for many': flow(
    [names(7)],
    names(7).map((id) => `t>${id}`),
    ['t'],
  ),
};

describe('layoutFlow', () => {
  it.each(Object.entries(SHAPES))('draws %s without a fault', (_, input) => {
    for (const fill of [0, 1400]) {
      const l = layoutFlow(input, fill);
      expect(faults(l)).toEqual([]);
      expect(hiddenLines(l)).toEqual([]);
    }
  });

  it('draws 400 flows of any shape without a fault', () => {
    for (let seed = 1; seed <= 400; seed++) {
      const l = layoutFlow(anyFlow(seed), seed % 2 ? 0 : 1200);
      expect({ seed, faults: faults(l), hidden: hiddenLines(l) }).toEqual({
        seed,
        faults: [],
        hidden: [],
      });
    }
    // Under a second alone, and many times that on a busy machine.
  }, 30_000);

  it('keeps the order of the steps from left to right, and the lanes from the top', () => {
    const l = layoutFlow(FACTORY);
    const at = (id: string) => l.nodes.find((n) => n.id === id)!;
    const row = ['build', 'build-check', 'qa', 'review'].map((id) => at(id).x);
    expect(row).toEqual([...row].sort((a, b) => a - b));
    expect(at('spec').y).toBeLessThan(at('build').y);
    expect(at('build').y).toBeLessThan(at('talk').y);
    // A step stands below the one that leads to it from the lane above.
    expect(at('person').x).toBe(at('review').x);
  });

  it('puts the note of several returns to one step on the line they share, once', () => {
    const l = layoutFlow(FACTORY);
    expect(l.notes.map((n) => n.text).sort()).toEqual([
      'a bug, or small',
      'accepted',
      'asks',
      'fails, twice at most',
      'fails, twice at most',
      'spec approved',
    ]);
    const back = l.edges.filter((e) => e.to === 'build' && e.kind === 'back');
    expect(back.filter((e) => e.joins)).toHaveLength(2);
  });

  it('stands even in a wide frame: equal nodes, equal gaps, and starts in the band of their lane', () => {
    const l = layoutFlow(FACTORY, 1362);
    const at = (id: string) => l.nodes.find((n) => n.id === id)!;
    expect(new Set(l.nodes.map((n) => n.w)).size).toBe(1);
    const row = ['asked', 'build', 'build-check', 'qa', 'review'].map(at);
    expect(new Set(row.slice(1).map((n) => n.h)).size).toBe(1);
    const gaps = row.slice(1).map((n, i) => n.x - (row[i]!.x + row[i]!.w));
    expect(Math.max(...gaps) - Math.min(...gaps)).toBeLessThan(2);
    expect(l.lanes).toHaveLength(3);
    const lanes = [['assigned', 'new'], ['asked'], ['comment', 'hour']];
    lanes.forEach((starts, i) => {
      const lane = l.lanes[i]!;
      expect([lane.x, lane.w]).toEqual([0, l.lanes[0]!.w]);
      for (const s of starts.map(at)) {
        expect(s.y).toBeGreaterThan(lane.y);
        expect(s.y + s.h).toBeLessThan(lane.y + lane.h);
      }
    });
  });

  it('draws a line that goes on level from a start without a small step', () => {
    const l = layoutFlow(FACTORY, 1362);
    expect(l.edges.find((e) => e.id === 'comment>talk')!.points).toHaveLength(2);
  });

  it('fills a wide frame, and does not tear a small flow apart', () => {
    const { width } = layoutFlow(FACTORY, 1350);
    expect(Math.abs(width - 1350)).toBeLessThan(50);
    const small = SHAPES['a step that skips others']!;
    expect(layoutFlow(small, 3000).width).toBeLessThan(1300);
  });

  it('wraps a long lane into rows of the same length', () => {
    const l = layoutFlow(flow([names(8)], chain(names(8))));
    const rows = new Set(l.nodes.map((n) => n.y + n.h / 2));
    expect(rows.size).toBe(2);
    expect(l.lanes).toHaveLength(1);
  });

  it('gives a long name the lines it needs', () => {
    const input = flow([['a', 'b']], ['a>b']);
    input.steps[0]!.title = 'Checks the migration of every database';
    const a = layoutFlow(input).nodes.find((n) => n.id === 'a')!;
    expect(a.title.length).toBeGreaterThan(1);
    expect(a.title.join(' ')).toBe('Checks the migration of every database');
    expect(faults(layoutFlow(input))).toEqual([]);
  });
});

describe('wrap', () => {
  it('breaks at spaces, and a word that is too long where it has to', () => {
    expect(wrap('one two three', 7)).toEqual(['one two', 'three']);
    expect(wrap('abcdefghij kl', 4)).toEqual(['abcd', 'efgh', 'ij', 'kl']);
    expect(wrap('factory-build-check', 14)).toEqual(['factory-build-', 'check']);
  });
});

describe('pathOf', () => {
  it('rounds the corners, less where the line is short', () => {
    const corner = [
      { x: 0, y: 0 },
      { x: 20, y: 0 },
      { x: 20, y: 6 },
    ];
    expect(pathOf(corner)).toBe('M0 0L17 0Q20 0 20 3L20 6');
  });
});
