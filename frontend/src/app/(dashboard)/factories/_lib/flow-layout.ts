/**
 * Where everything in a factory's diagram stands. Pure geometry in pixels, computed from the flow alone.
 *
 * The steps stand on a grid: lanes are rows, and a long lane takes several. A lane is a band over the whole width, and
 * what starts the work in it stands at its left edge. Between the nodes run channels:
 * a gutter beside every column, and a channel above and below every row. A line leaves a node, turns only
 * inside channels, and enters another node, so none runs through a node. Lines that lead to the same step with
 * the same note are one net: they share a track and join. Every other line in a channel has a track of its own,
 * and a channel is as wide as its tracks and labels need.
 */

export type EdgeKind = 'start' | 'next' | 'back';

export interface LayoutNode {
  id: string;
  title: string;
  /** Smaller lines under the title. */
  lines: string[];
}

export interface LayoutStep extends LayoutNode {
  /** Index of its lane. */
  lane: number;
}

export interface LayoutEdge {
  id: string;
  from: string;
  to: string;
  kind: EdgeKind;
  note?: string | undefined;
}

export interface FlowInput {
  /** The names of the lanes, "" for one without a name. */
  lanes: string[];
  starts: LayoutNode[];
  steps: LayoutStep[];
  edges: LayoutEdge[];
}

export interface Rect {
  x: number;
  y: number;
  w: number;
  h: number;
}

export interface Point {
  x: number;
  y: number;
}

export interface PlacedNode extends Rect {
  id: string;
  /** The title broken into lines that fit. */
  title: string[];
  lines: string[];
}

export interface PlacedEdge extends LayoutEdge {
  /** The whole way, from node to node. */
  points: Point[];
  /** The part to draw: it ends where the line joins another one of its net. */
  drawn: Point[];
  /** It joins another line, so it has no arrow of its own. */
  joins: boolean;
}

export interface PlacedNote extends Rect {
  text: string;
  kind: EdgeKind;
  edges: string[];
}

export interface PlacedLane extends Rect {
  title: (Rect & { text: string }) | null;
}

export interface FlowLayout {
  width: number;
  height: number;
  lanes: PlacedLane[];
  nodes: PlacedNode[];
  edges: PlacedEdge[];
  notes: PlacedNote[];
}

// ── Sizes ─────────────────────────────────────────────────────────────────────

/** Every character of the mono font is 0.6 em wide. */
export const TITLE_SIZE = 13;
export const LINE_SIZE = 11.5;
export const NOTE_SIZE = 11;
const charWidth = (size: number) => size * 0.6;

/** Beside the icon on the left, and the border on the right. */
export const NODE_INSET = { left: 44, right: 12 };
const NODE = { min: 150, max: 246, minHeight: 58, padding: 12, title: 18, line: 16 };
const NOTE_HEIGHT = 20;
const PANEL = { padding: 16, title: 34, gap: 16 };
/** From a node to the first track beside it, which leaves room for an arrow. */
const FIRST_TRACK = 8;
const TRACK = 14;
const NOTE_TRACK = NOTE_HEIGHT + 6;
const GUTTER = 44;
const GUTTER_TRACK = 12;
/** How wide a gutter may become to fill a wide frame. */
const GUTTER_MAX = 140;
/** Between two starts in a lane. */
const START_GAP = 14;
/** Where lines from above enter, from the right edge of a node. The left half is for the tickets at its corner. */
const FROM_ABOVE = 40;
/** Between two lines that enter or leave the same side of a node. */
const SLOT = 18;
/** A longer lane goes on in another row. */
const PER_ROW = 6;

export const noteWidth = (text: string) => Math.ceil(text.length * charWidth(NOTE_SIZE)) + 18;

/** Where a word that is too long is split: after a hyphen or the like, else at the limit. */
function splitAt(word: string, max: number): number {
  for (let i = max; i > 2; i--) if ('-_/.'.includes(word[i - 1]!)) return i;
  return max;
}

/** Breaks a text at its spaces so that no line has more than `max` characters. A longer word is split. */
export function wrap(text: string, max: number): string[] {
  const out: string[] = [];
  let line = '';
  for (const word of text.split(' ')) {
    let rest = word;
    if (line && line.length + 1 + rest.length <= max) {
      line += ` ${rest}`;
      continue;
    }
    if (line) out.push(line);
    while (rest.length > max) {
      const cut = splitAt(rest, max);
      out.push(rest.slice(0, cut));
      rest = rest.slice(cut);
    }
    line = rest;
  }
  if (line) out.push(line);
  return out;
}

/** The width a node asks for: its title in two lines at most, and its other lines whole. */
function wantedWidth(n: LayoutNode): number {
  let chars = Math.min(n.title.length, 14);
  while (wrap(n.title, chars).length > (n.title.length > 20 ? 2 : 1)) chars++;
  const lines = Math.max(0, ...n.lines.map((l) => l.length)) * charWidth(LINE_SIZE);
  const text = Math.max(chars * charWidth(TITLE_SIZE), lines);
  return Math.ceil(text + NODE_INSET.left + NODE_INSET.right + 2);
}

const columnWidth = (nodes: LayoutNode[]) =>
  Math.min(NODE.max, Math.max(NODE.min, ...nodes.map(wantedWidth)));

function sized(n: LayoutNode, w: number): Omit<PlacedNode, 'x' | 'y'> {
  const room = w - NODE_INSET.left - NODE_INSET.right;
  const title = wrap(n.title, Math.max(6, Math.floor(room / charWidth(TITLE_SIZE))));
  const text = title.length * NODE.title + n.lines.length * NODE.line;
  return {
    id: n.id,
    w,
    h: Math.max(NODE.minHeight, text + 2 * NODE.padding),
    title,
    lines: n.lines,
  };
}

// ── The grid ──────────────────────────────────────────────────────────────────

interface Cell {
  step: LayoutStep;
  row: number;
  col: number;
}

interface Grid {
  cells: Map<string, Cell>;
  /** The lane of each row. */
  rows: number[];
  cols: number;
  at: (row: number, col: number) => Cell | undefined;
}

/** Places the steps of each lane from left to right. A step under the one that leads to it stands below it, if there is room. */
function makeGrid({ lanes, steps, edges }: FlowInput): Grid {
  const rows: { lane: number; steps: LayoutStep[] }[] = [];
  lanes.forEach((_, lane) => {
    const mine = steps.filter((s) => s.lane === lane);
    if (mine.length === 0) return;
    const count = Math.ceil(mine.length / PER_ROW);
    const size = Math.ceil(mine.length / count);
    for (let i = 0; i < mine.length; i += size) rows.push({ lane, steps: mine.slice(i, i + size) });
  });
  const cols = Math.max(1, ...rows.map((r) => r.steps.length));
  const cells = new Map<string, Cell>();
  rows.forEach(({ steps: mine }, row) => {
    let free = 0;
    mine.forEach((step, i) => {
      const above = edges
        .filter((e) => e.kind === 'next' && e.to === step.id)
        .map((e) => cells.get(e.from))
        .filter((c) => c !== undefined && c.row < row);
      const wanted = Math.max(-1, ...above.map((c) => c!.col));
      const col = Math.min(Math.max(free, wanted), cols - (mine.length - i));
      cells.set(step.id, { step, row, col });
      free = col + 1;
    });
  });
  const byPlace = new Map([...cells.values()].map((c) => [`${c.row}/${c.col}`, c]));
  return {
    cells,
    rows: rows.map((r) => r.lane),
    cols,
    at: (row, col) => byPlace.get(`${row}/${col}`),
  };
}

// ── The routes ────────────────────────────────────────────────────────────────

type Side = 'left' | 'right' | 'top' | 'bottom';

/**
 * A channel, and which part of it a line takes. Places along a channel are counted in half steps, so that they are
 * known before the pixels are: gutter c is 2c and column c is 2c + 1; a row r has 3r above it, 3r + 1 and 3r + 2 below.
 */
interface Leg {
  channel: string;
  lo: number;
  hi: number;
  part: Part;
}

/**
 * In a gutter, whether the line comes from the node on the left, goes into the one on the right, or passes. The tracks of
 * these stand in this order, so that a line that leaves a row never lies on one that arrives in it.
 */
type Part = 'leaves' | 'passes' | 'arrives';
const PARTS: Part[] = ['leaves', 'passes', 'arrives'];

interface Route {
  edge: LayoutEdge;
  net: string;
  exit: Side;
  entry: Side;
  legs: Leg[];
}

const above = (row: number) => `h:${row}:above`;
const below = (row: number) => `h:${row}:below`;
const gutter = (col: number) => `v:${col}`;
/** The channel between the starts and the lanes. */
const STARTS = 'v:starts';
const STARTS_AT = -1;
const isHorizontal = (channel: string) => channel.startsWith('h');

const inGutter = (col: number) => 2 * col;
const inColumn = (col: number) => 2 * col + 1;
const atAbove = (row: number) => 3 * row;
const atRow = (row: number) => 3 * row + 1;
const atBelow = (row: number) => 3 * row + 2;

const leg = (channel: string, a: number, b: number, part: Part = 'passes'): Leg => ({
  channel,
  lo: Math.min(a, b),
  hi: Math.max(a, b),
  part,
});

/** The name of a net's track in a channel. */
const trackName = (net: string, part: Part) => `${part}/${net}`;

function routeStart(grid: Grid, edge: LayoutEdge, fromRow: number): Omit<Route, 'edge' | 'net'> {
  const to = grid.cells.get(edge.to)!;
  let clear = true;
  for (let c = 0; c < to.col; c++) clear &&= !grid.at(to.row, c);
  // A note stands on the line above the step, which has room for it.
  if (edge.note) {
    return {
      exit: 'right',
      entry: 'top',
      legs: [
        leg(STARTS, atRow(fromRow), atAbove(to.row)),
        leg(above(to.row), STARTS_AT, inColumn(to.col)),
      ],
    };
  }
  if (clear) {
    return {
      exit: 'right',
      entry: 'left',
      legs: [leg(STARTS, atRow(fromRow), atRow(to.row))],
    };
  }
  return {
    exit: 'right',
    entry: 'left',
    legs: [
      leg(STARTS, atRow(fromRow), atAbove(to.row)),
      leg(above(to.row), STARTS_AT, inGutter(to.col)),
      leg(gutter(to.col), atAbove(to.row), atRow(to.row), 'arrives'),
    ],
  };
}

function routeNext(grid: Grid, from: Cell, to: Cell): Omit<Route, 'edge' | 'net'> {
  const out = from.col + 1;
  if (from.row === to.row) {
    let clear = to.col >= out;
    for (let c = out; c < to.col; c++) clear &&= !grid.at(from.row, c);
    if (clear) return { exit: 'right', entry: 'left', legs: [] };
    return {
      exit: 'right',
      entry: 'left',
      legs: [
        leg(gutter(out), atRow(from.row), atAbove(from.row), 'leaves'),
        leg(above(from.row), inGutter(out), inGutter(to.col)),
        leg(gutter(to.col), atAbove(to.row), atRow(to.row), 'arrives'),
      ],
    };
  }
  if (to.row > from.row) {
    let clear = from.col === to.col;
    for (let r = from.row + 1; r < to.row; r++) clear &&= !grid.at(r, from.col);
    if (clear) return { exit: 'bottom', entry: 'top', legs: [] };
    return {
      exit: 'right',
      entry: 'top',
      legs: [
        leg(gutter(out), atRow(from.row), atAbove(to.row), 'leaves'),
        leg(above(to.row), inGutter(out), inColumn(to.col)),
      ],
    };
  }
  return {
    exit: 'right',
    entry: 'bottom',
    legs: [
      leg(gutter(out), atRow(from.row), atBelow(to.row), 'leaves'),
      leg(below(to.row), inGutter(out), inColumn(to.col)),
    ],
  };
}

function routeBack(from: Cell, to: Cell): Omit<Route, 'edge' | 'net'> {
  if (from.row === to.row) {
    return {
      exit: 'bottom',
      entry: 'bottom',
      legs: [leg(below(from.row), inColumn(from.col), inColumn(to.col))],
    };
  }
  const by = from.col > to.col ? to.col + 1 : to.col;
  return {
    exit: 'bottom',
    entry: 'bottom',
    legs: [
      leg(below(from.row), inColumn(from.col), inGutter(by)),
      leg(gutter(by), atBelow(from.row), atBelow(to.row)),
      leg(below(to.row), inGutter(by), inColumn(to.col)),
    ],
  };
}

function routeAll(input: FlowInput, grid: Grid): Route[] {
  const startIds = new Set(input.starts.map((s) => s.id));
  // A start stands about level with the first step it leads to.
  const rowOfStart = (id: string) =>
    Math.min(
      ...input.edges.filter((e) => e.from === id).map((e) => grid.cells.get(e.to)?.row ?? 0),
    );
  return input.edges.flatMap((edge): Route[] => {
    const to = grid.cells.get(edge.to);
    const from = grid.cells.get(edge.from);
    if (!to || edge.from === edge.to) return [];
    const net = `${edge.kind}>${edge.to}:${edge.note ?? ''}`;
    if (startIds.has(edge.from)) {
      return [{ edge, net, ...routeStart(grid, edge, rowOfStart(edge.from)) }];
    }
    if (!from) return [];
    return [
      { edge, net, ...(edge.kind === 'back' ? routeBack(from, to) : routeNext(grid, from, to)) },
    ];
  });
}

// ── Tracks ────────────────────────────────────────────────────────────────────

interface Track {
  size: number;
  part: string;
  /** From the side of the channel that is nearest the nodes, or the left one of a gutter. */
  center: number;
}

interface Channel {
  size: number;
  trackOf: Map<string, Track>;
}

/** What stands on a horizontal line of a net. */
interface NoteSpot {
  route: Route;
  channel: string;
  lo: number;
  hi: number;
}

/** The line that carries a net's note: the longest horizontal part of it. A straight line down has its note above the step. */
function noteSpots(routes: Route[], grid: Grid): Map<string, NoteSpot> {
  const spots = new Map<string, NoteSpot>();
  for (const route of routes) {
    if (!route.edge.note) continue;
    const flat = route.legs.filter((l) => isHorizontal(l.channel));
    const best = flat.sort((a, b) => b.hi - b.lo - (a.hi - a.lo))[0];
    const to = grid.cells.get(route.edge.to)!;
    let spot: NoteSpot | null = null;
    if (best) spot = { route, ...best };
    else if (route.entry === 'top')
      spot = { route, channel: above(to.row), lo: inGutter(to.col), hi: inGutter(to.col + 1) };
    if (!spot) continue;
    const known = spots.get(route.net);
    if (!known || spot.hi - spot.lo > known.hi - known.lo) spots.set(route.net, spot);
  }
  return spots;
}

/** Gives every net in a channel a track. The shortest stand nearest the nodes, so the lines nest. */
function makeChannels(routes: Route[], spots: Map<string, NoteSpot>): Map<string, Channel> {
  const spans = new Map<string, Map<string, { lo: number; hi: number }>>();
  const add = (channel: string, net: string, lo: number, hi: number) => {
    const nets = spans.get(channel) ?? new Map<string, { lo: number; hi: number }>();
    const known = nets.get(net);
    nets.set(net, { lo: Math.min(lo, known?.lo ?? lo), hi: Math.max(hi, known?.hi ?? hi) });
    spans.set(channel, nets);
  };
  for (const r of routes) {
    for (const l of r.legs) add(l.channel, trackName(r.net, l.part), l.lo, l.hi);
  }
  const noted = new Set<string>();
  for (const [net, s] of spots) {
    add(s.channel, trackName(net, 'passes'), s.lo, s.hi);
    noted.add(`${s.channel} ${trackName(net, 'passes')}`);
  }

  const out = new Map<string, Channel>();
  for (const [channel, nets] of spans) {
    const flat = isHorizontal(channel);
    const tracks: { size: number; part: string; spans: { lo: number; hi: number }[] }[] = [];
    const at = new Map<string, number>();
    const partOf = (name: string) => name.slice(0, name.indexOf('/')) as Part;
    const inOrder = [...nets].sort(
      ([a, x], [b, y]) =>
        PARTS.indexOf(partOf(a)) - PARTS.indexOf(partOf(b)) ||
        x.hi - x.lo - (y.hi - y.lo) ||
        (a < b ? -1 : 1),
    );
    for (const [net, span] of inOrder) {
      const part = partOf(net);
      // Where a start stands is known only later, so its line shares with no other net.
      let i =
        channel === STARTS
          ? -1
          : tracks.findIndex(
              (t) => t.part === part && t.spans.every((s) => s.hi < span.lo || s.lo > span.hi),
            );
      if (i < 0) i = tracks.push({ size: flat ? TRACK : GUTTER_TRACK, part, spans: [] }) - 1;
      const track = tracks[i]!;
      track.spans.push(span);
      if (noted.has(`${channel} ${net}`)) track.size = NOTE_TRACK;
      at.set(net, i);
    }
    let edge = flat ? FIRST_TRACK : 0;
    const placed = tracks.map(({ size, part }) => {
      const track = { size, part, center: edge + size / 2 };
      edge += size;
      return track;
    });
    out.set(channel, {
      size: edge,
      trackOf: new Map([...at].map(([net, i]) => [net, placed[i]!])),
    });
  }
  return out;
}

// ── Pixels ────────────────────────────────────────────────────────────────────

interface Frame {
  nodes: Map<string, PlacedNode>;
  lanes: PlacedLane[];
  width: number;
  height: number;
  /** Where the lines of a net run in a channel: y of a horizontal one, x of a gutter. */
  line: (channel: string, net: string, part?: Part) => number;
}

/** The narrowest gutter that holds its tracks, and the note of a line that crosses it straight. */
function gutterWidths(grid: Grid, channels: Map<string, Channel>, routes: Route[]): number[] {
  return Array.from({ length: grid.cols + 1 }, (_, c) => {
    const tracks = channels.get(gutter(c))?.size ?? 0;
    const inner = c > 0 && c < grid.cols;
    if (!inner) return PANEL.padding + (tracks ? tracks + 10 : 0);
    const notes = routes
      .filter((r) => r.legs.length === 0 && r.entry === 'left' && r.edge.note)
      .filter((r) => {
        const [from, to] = [grid.cells.get(r.edge.from)!.col, grid.cells.get(r.edge.to)!.col];
        return to === c && from === c - 1;
      })
      .map((r) => noteWidth(r.edge.note!) + 40);
    return Math.max(GUTTER, tracks + 32, ...notes);
  });
}

function placeFrame(
  input: FlowInput,
  grid: Grid,
  channels: Map<string, Channel>,
  gutters: number[],
  /** The width of every node, or 0 for as wide as its column needs. */
  nodeWidth: number,
): Frame {
  const nodes = new Map<string, PlacedNode>();
  const stepsIn = (test: (c: Cell) => boolean) => [...grid.cells.values()].filter(test);
  const size = (channel: string) => channels.get(channel)?.size ?? 0;

  // Across: the starts, the channel beside them, then the columns between their gutters.
  const startWidth = input.starts.length > 0 ? nodeWidth || columnWidth(input.starts) : 0;
  const startsEnd = startWidth ? PANEL.padding + startWidth : 0;
  const lanesAt = startWidth ? startsEnd + PANEL.gap + size(STARTS) : 0;
  const columnX: number[] = [];
  const widths: number[] = [];
  const gutterX: number[] = [];
  let x = lanesAt;
  for (let c = 0; c <= grid.cols; c++) {
    gutterX.push(x);
    x += gutters[c]!;
    if (c === grid.cols) break;
    columnX.push(x);
    widths.push(nodeWidth || columnWidth(stepsIn((s) => s.col === c).map((s) => s.step)));
    x += widths[c]!;
  }
  const width = x;

  // Down: each lane with its title, and in it the rows between their channels.
  const boxes = new Map(
    [...grid.cells.values()].map((c) => [c.step.id, sized(c.step, widths[c.col]!)]),
  );
  const starts = input.starts.map((s) => sized(s, startWidth));
  const heights = grid.rows.map((_, r) =>
    Math.max(...stepsIn((c) => c.row === r).map((c) => boxes.get(c.step.id)!.h)),
  );
  const heading = (lane: number) => (input.lanes[lane] ? PANEL.title : PANEL.padding);
  const rowsOf = (lane: number) => grid.rows.flatMap((l, r) => (l === lane ? [r] : []));
  const used = [...new Set(grid.rows)];
  const groups = groupStarts(input, grid, starts);
  // A lane is high enough for its rows, and for what starts them.
  const spareOf = (lane: number) => {
    const rows = rowsOf(lane);
    const natural = rows.reduce((n, r) => n + size(above(r)) + heights[r]! + size(below(r)) + 8, 0);
    const mine = rows.flatMap((r) => groups.get(r) ?? []);
    return Math.max(0, stackHeight(mine) - natural + 4) / rows.length;
  };

  const rowTop: number[] = [];
  const rowBottom: number[] = [];
  const lanes: PlacedLane[] = [];
  let y = 0;
  for (const lane of used) {
    const top = y;
    const spare = spareOf(lane);
    y += heading(lane);
    const first = y;
    for (const r of rowsOf(lane)) {
      y += 4 + size(above(r)) + spare / 2;
      rowTop[r] = y;
      for (const c of stepsIn((s) => s.row === r)) {
        // The nodes of a row are equally high.
        const box = { ...boxes.get(c.step.id)!, h: heights[r]! };
        nodes.set(box.id, { ...box, x: columnX[c.col]!, y });
      }
      y += heights[r]!;
      rowBottom[r] = y;
      y += size(below(r)) + 4 + spare / 2;
    }
    y += PANEL.padding - 4;
    const mine = rowsOf(lane).map((r) => ({
      boxes: groups.get(r) ?? [],
      level: (rowTop[r]! + rowBottom[r]!) / 2,
    }));
    placeStarts(mine, nodes, first, y - PANEL.padding);
    lanes.push({ x: 0, y: top, w: width, h: y - top, title: null });
    y += PANEL.gap;
  }
  const height = y - PANEL.gap;

  const line = (channel: string, net: string, part: Part = 'passes') => {
    const track = channels.get(channel)!.trackOf.get(trackName(net, part))!;
    if (channel === STARTS) return startsEnd + PANEL.gap + track.center;
    const [axis, index, side] = channel.split(':');
    const i = Number(index);
    if (axis === 'v') {
      const free = gutters[i]! - channels.get(channel)!.size;
      return gutterX[i]! + free / 2 + track.center;
    }
    return side === 'above' ? rowTop[i]! - track.center : rowBottom[i]! + track.center;
  };
  return { nodes, lanes, width, height, line };
}

type Box = Omit<PlacedNode, 'x' | 'y'>;

const stackHeight = (boxes: Box[]) =>
  boxes.reduce((n, b) => n + b.h + START_GAP, 0) - (boxes.length > 0 ? START_GAP : 0);

/**
 * The starts by the row of the first step they lead to. In a row, one whose line goes over the steps stands above those
 * whose lines go straight, so that they do not cross.
 */
function groupStarts(input: FlowInput, grid: Grid, starts: Box[]): Map<number, Box[]> {
  const placed = starts.map((box, i) => {
    const edges = input.edges.filter((e) => e.from === box.id && grid.cells.has(e.to));
    const first = edges
      .map((edge) => ({ edge, cell: grid.cells.get(edge.to)! }))
      .sort((a, b) => a.cell.row - b.cell.row || a.cell.col - b.cell.col)[0];
    const row = first?.cell.row ?? grid.rows.length - 1;
    const over = first !== undefined && routeStart(grid, first.edge, row).legs.length > 1;
    return { box, i, row, rank: first ? (over ? 0 : 1) : 2 };
  });
  placed.sort((a, b) => a.row - b.row || a.rank - b.rank || a.i - b.i);
  const groups = new Map<number, Box[]>();
  for (const { box, row } of placed) groups.set(row, [...(groups.get(row) ?? []), box]);
  return groups;
}

/** Puts the starts of a lane beside the rows they lead to, each group around the middle of its row, between two heights. */
function placeStarts(
  rows: { boxes: Box[]; level: number }[],
  nodes: Map<string, PlacedNode>,
  from: number,
  to: number,
) {
  let free = from;
  const tops: { box: Box; y: number }[] = [];
  for (const { boxes, level } of rows) {
    let y = Math.max(free, level - stackHeight(boxes) / 2);
    for (const box of boxes) {
      tops.push({ box, y });
      y += box.h + START_GAP;
      free = y;
    }
  }
  let end = to;
  for (const top of tops.reverse()) {
    top.y = Math.min(top.y, end - top.box.h);
    end = top.y - START_GAP;
    nodes.set(top.box.id, { ...top.box, x: PANEL.padding, y: top.y });
  }
}

function titleBox(text: string, x: number, y: number): Rect {
  return { x, y: y + 11, w: Math.ceil(text.length * charWidth(12)) + 2, h: 18 };
}

// ── Lines ─────────────────────────────────────────────────────────────────────

/** Where the lines meet the sides of the nodes, by route. */
interface Ports {
  exit: Point;
  entry: Point;
}

function placePorts(routes: Route[], frame: Frame): Map<Route, Ports> {
  interface Use {
    key: string;
    /** Where the line goes from here: before the others, straight on, or after them. */
    way: number;
    routes: { route: Route; end: 'exit' | 'entry' }[];
  }
  const sides = new Map<string, Use[]>();
  const note = (route: Route, end: 'exit' | 'entry') => {
    const node = end === 'exit' ? route.edge.from : route.edge.to;
    const other = end === 'exit' ? route.edge.to : route.edge.from;
    const side = route[end];
    const here = frame.nodes.get(node)!;
    const there = frame.nodes.get(other)!;
    let way = 0;
    if (side === 'top' || side === 'bottom') {
      way = route.legs.length === 0 ? 0 : Math.sign(there.x - here.x) || 1;
    } else if (side === 'left') {
      // The line from the step before stays level, so what starts a step from outside enters above it.
      way = route.edge.kind === 'start' ? -1 : 0;
    }
    // Lines of one net end together, and all lines that go on to the right leave together.
    const key = side === 'right' ? 'out' : end === 'entry' ? route.net : `${route.edge.id}`;
    const uses = sides.get(`${node}/${side}`) ?? [];
    const known = uses.find((u) => u.key === key);
    if (known) known.routes.push({ route, end });
    else uses.push({ key, way, routes: [{ route, end }] });
    sides.set(`${node}/${side}`, uses);
  };
  for (const r of routes) {
    note(r, 'exit');
    note(r, 'entry');
  }

  const out = new Map<Route, Ports>(
    routes.map((r) => [r, { exit: { x: 0, y: 0 }, entry: { x: 0, y: 0 } }]),
  );
  for (const [place, uses] of sides) {
    const cut = place.lastIndexOf('/');
    const n = frame.nodes.get(place.slice(0, cut))!;
    const side = place.slice(cut + 1) as Side;
    uses.sort((a, b) => a.way - b.way);
    const level = uses.findIndex((u) => u.way === 0);
    const middle = level >= 0 ? level : (uses.length - 1) / 2;
    const length = side === 'left' || side === 'right' ? n.h : n.w;
    const step = Math.min(SLOT, (length - 20) / Math.max(1, uses.length));
    uses.forEach((u, i) => {
      const off = (i - middle) * step;
      const at: Point = {
        left: { x: n.x, y: n.y + n.h / 2 + off },
        right: { x: n.x + n.w, y: n.y + n.h / 2 + off },
        top: { x: n.x + Math.max(n.w / 2, n.w - FROM_ABOVE) + off, y: n.y },
        bottom: { x: n.x + n.w / 2 + off, y: n.y + n.h },
      }[side];
      for (const { route, end } of u.routes) out.get(route)![end] = at;
    });
  }
  keepStartsApart(routes, out, frame);
  // A straight line down keeps its place on both nodes.
  for (const [r, p] of out) {
    if (r.exit === 'bottom' && r.legs.length === 0) p.exit = { ...p.exit, x: p.entry.x };
  }
  return out;
}

/**
 * A line leaves a start as high as it goes on, if that is still at its side, so that it makes no small step. Else it
 * leaves in the middle. It may be level there with one that another start sends to the lanes, and would then lie on it:
 * it leaves a little higher or lower instead.
 */
function keepStartsApart(routes: Route[], ports: Map<Route, Ports>, frame: Frame) {
  const mine = routes.filter((r) => r.legs[0]?.channel === STARTS);
  const levels = mine.map((r) => ({
    net: r.net,
    y: r.legs[1] ? frame.line(r.legs[1].channel, r.net) : ports.get(r)!.entry.y,
  }));
  const moved = new Map<string, number>();
  for (const r of mine) {
    const { edge } = r;
    if (moved.has(edge.from)) continue;
    const { y } = ports.get(r)!.exit;
    const own = new Set(mine.filter((o) => o.edge.from === edge.from).map((o) => o.net));
    const reach = frame.nodes.get(edge.from)!.h / 2 - 10;
    const straight = levels
      .flatMap((l) => (own.has(l.net) && Math.abs(l.y - y) <= reach ? [l.y - y] : []))
      .sort((a, b) => Math.abs(a) - Math.abs(b));
    const free = [...straight, 0, 6, -6, 12, -12, 18, -18].find((d) =>
      levels.every((l) => own.has(l.net) || Math.abs(l.y - (y + d)) >= 5),
    );
    moved.set(edge.from, y + (free ?? 0));
  }
  for (const r of mine) {
    const p = ports.get(r)!;
    p.exit = { ...p.exit, y: moved.get(r.edge.from)! };
  }
}

const same = (a: number, b: number) => Math.abs(a - b) < 0.01;

/** Drops points that do not turn. */
function simplify(points: Point[]): Point[] {
  const out: Point[] = [];
  for (const p of points) {
    const a = out.at(-1);
    const b = out.at(-2);
    if (a && same(a.x, p.x) && same(a.y, p.y)) continue;
    if (a && b && ((same(a.x, b.x) && same(a.x, p.x)) || (same(a.y, b.y) && same(a.y, p.y))))
      out.pop();
    out.push(p);
  }
  return out;
}

function pointsOf(route: Route, ports: Ports, frame: Frame): Point[] {
  const points = [ports.exit];
  for (const l of route.legs) {
    const last = points.at(-1)!;
    const at = frame.line(l.channel, route.net, l.part);
    points.push(isHorizontal(l.channel) ? { x: last.x, y: at } : { x: at, y: last.y });
  }
  const last = points.at(-1)!;
  const sideways = route.entry === 'left' || route.entry === 'right';
  points.push(sideways ? { x: last.x, y: ports.entry.y } : { x: ports.entry.x, y: last.y });
  points.push(ports.entry);
  return simplify(points);
}

export type Segment = readonly [Point, Point];

export const segmentsOf = (points: Point[]): Segment[] =>
  points.slice(1).map((p, i) => [points[i]!, p] as const);

/** Where the way from `a` to `b` first touches a segment, or null. All lines are level or upright. */
function touch([a, b]: Segment, [c, d]: Segment): Point | null {
  const within = (v: number, p: number, q: number) =>
    v >= Math.min(p, q) - 0.01 && v <= Math.max(p, q) + 0.01;
  const level = same(a.y, b.y);
  const otherLevel = same(c.y, d.y);
  if (level !== otherLevel) {
    const p = level ? { x: c.x, y: a.y } : { x: a.x, y: c.y };
    const hit =
      within(p.x, a.x, b.x) &&
      within(p.x, c.x, d.x) &&
      within(p.y, a.y, b.y) &&
      within(p.y, c.y, d.y);
    return hit ? p : null;
  }
  if (level ? !same(a.y, c.y) : !same(a.x, c.x)) return null;
  const axis = level ? 'x' : 'y';
  const forward = b[axis] >= a[axis];
  const [lo, hi] = [Math.min(c[axis], d[axis]), Math.max(c[axis], d[axis])];
  const entry = forward ? Math.max(a[axis], lo) : Math.min(a[axis], hi);
  return within(entry, a[axis], b[axis]) && within(entry, lo, hi) ? { ...a, [axis]: entry } : null;
}

export const lengthOf = (points: Point[]) =>
  segmentsOf(points).reduce((n, [a, b]) => n + Math.abs(a.x - b.x) + Math.abs(a.y - b.y), 0);

/**
 * Draws the straightest line of each net whole, else the longest, and the others up to where they join it. A line that
 * leaves a node together with another one begins where they part. So two dashed lines never lie on each other.
 */
function joinNets(lines: { route: Route; points: Point[] }[]): PlacedEdge[] {
  const drawnOf = new Map<string, Segment[]>();
  const heads = new Map<string, number>();
  const result = new Map<string, PlacedEdge>();
  const turns = (points: Point[]) => (points.length > 2 ? 1 : 0);
  const inOrder = [...lines].sort(
    (a, b) => turns(a.points) - turns(b.points) || lengthOf(b.points) - lengthOf(a.points),
  );
  for (const { route, points } of inOrder) {
    const before = drawnOf.get(route.net) ?? [];
    let drawn = points;
    let joins = false;
    for (const [i, seg] of segmentsOf(points).entries()) {
      const hits = before
        .flatMap((s) => touch(seg, s) ?? [])
        .sort((p, q) => lengthOf([seg[0], p]) - lengthOf([seg[0], q]));
      if (hits[0]) {
        drawn = simplify([...points.slice(0, i + 1), hits[0]]);
        joins = true;
        break;
      }
    }
    drawnOf.set(route.net, [...before, ...segmentsOf(drawn)]);
    const [first, second] = [drawn[0]!, drawn[1]!];
    const side = `${route.edge.from}/${route.exit}/${first.x}/${first.y}`;
    const head = lengthOf([first, second]);
    const shared = Math.min(head, heads.get(side) ?? 0);
    heads.set(side, Math.max(head, heads.get(side) ?? 0));
    if (shared > 0) drawn = simplify([toward(first, second, shared), ...drawn.slice(1)]);
    result.set(route.edge.id, { ...route.edge, points, drawn, joins });
  }
  return lines.map(({ route }) => result.get(route.edge.id)!);
}

/**
 * Lets lines from the starts share a track when they run at different heights. That is known only once the starts have
 * their places, which do not depend on the tracks. Returns whether there are fewer tracks now.
 */
function shareStartTracks(
  channels: Map<string, Channel>,
  lines: { route: Route; points: Point[] }[],
): boolean {
  const channel = channels.get(STARTS);
  if (!channel) return false;
  const spans = new Map<string, { lo: number; hi: number }>();
  for (const { route, points } of lines) {
    if (route.legs[0]?.channel !== STARTS) continue;
    const name = trackName(route.net, 'passes');
    const ys = [points[0]!.y, points[1]!.y, points[2]?.y ?? points[1]!.y];
    const known = spans.get(name);
    spans.set(name, {
      lo: Math.min(...ys, known?.lo ?? Infinity),
      hi: Math.max(...ys, known?.hi ?? -Infinity),
    });
  }
  const tracks: { track: Track; spans: { lo: number; hi: number }[] }[] = [];
  const before = channel.trackOf.size;
  for (const [name, span] of [...spans].sort(([, a], [, b]) => a.lo - b.lo)) {
    let at = tracks.find((t) => t.spans.every((s) => s.hi + 10 < span.lo || s.lo > span.hi + 10));
    if (!at) {
      const center = (tracks.length + 0.5) * GUTTER_TRACK;
      at = { track: { size: GUTTER_TRACK, part: 'passes', center }, spans: [] };
      tracks.push(at);
    }
    at.spans.push(span);
    channel.trackOf.set(name, at.track);
  }
  channel.size = tracks.length * GUTTER_TRACK;
  return tracks.length < before;
}

/** How often lines of two nets cross. */
function countCrossings(lines: { route: Route; points: Point[] }[]): number {
  let n = 0;
  const segments = lines.map(({ route, points }) => ({ net: route.net, list: segmentsOf(points) }));
  segments.forEach((a, i) => {
    for (const b of segments.slice(i + 1)) {
      if (a.net === b.net) continue;
      for (const p of a.list) for (const q of b.list) if (cross(p, q)) n++;
    }
  });
  return n;
}

const cross = ([a, b]: Segment, [c, d]: Segment) => {
  if (same(a.y, b.y) === same(c.y, d.y)) return false;
  const [flat, up] = same(a.y, b.y)
    ? [
        [a, b],
        [c, d],
      ]
    : [
        [c, d],
        [a, b],
      ];
  const between = (v: number, p: number, q: number) =>
    v > Math.min(p, q) + 0.5 && v < Math.max(p, q) - 0.5;
  return between(up[0]!.x, flat[0]!.x, flat[1]!.x) && between(flat[0]!.y, up[0]!.y, up[1]!.y);
};

/** Swaps neighbouring tracks of the same size as long as fewer lines cross then. */
function untangle(channels: Channel[], crossings: () => number) {
  let least = crossings();
  for (let round = 0; round < 3 && least > 0; round++) {
    const before = least;
    for (const { trackOf } of channels) {
      const tracks = [...new Set(trackOf.values())].sort((a, b) => a.center - b.center);
      for (let i = 1; i < tracks.length; i++) {
        const [a, b] = [tracks[i - 1]!, tracks[i]!];
        if (a.size !== b.size || a.part !== b.part) continue;
        [a.center, b.center] = [b.center, a.center];
        const now = crossings();
        if (now < least) {
          least = now;
          [tracks[i - 1], tracks[i]] = [b, a];
        } else [a.center, b.center] = [b.center, a.center];
      }
    }
    if (least === before) break;
  }
  crossings();
}

// ── Notes and titles ──────────────────────────────────────────────────────────

export const overlaps = (a: Rect, b: Rect, gap = 0) =>
  a.x < b.x + b.w + gap && b.x < a.x + a.w + gap && a.y < b.y + b.h + gap && b.y < a.y + a.h + gap;

/** Whether a segment touches the inside of a box. */
export function crosses([a, b]: Segment, box: Rect, inset = 0): boolean {
  return (
    Math.max(a.x, b.x) > box.x + inset &&
    Math.min(a.x, b.x) < box.x + box.w - inset &&
    Math.max(a.y, b.y) > box.y + inset &&
    Math.min(a.y, b.y) < box.y + box.h - inset
  );
}

/** The horizontal part of a line that a note stands on, and how much longer it would have to be. */
function noteLine(spot: NoteSpot, points: Point[], y: number): Segment | null {
  const flat = segmentsOf(points).filter(([a, b]) => same(a.y, b.y) && same(a.y, y));
  return flat.sort((p, q) => lengthOf([...q]) - lengthOf([...p]))[0] ?? null;
}

function placeNotes(
  spots: Map<string, NoteSpot>,
  routes: { route: Route; points: Point[] }[],
  frame: Frame,
): PlacedNote[] {
  const notes: PlacedNote[] = [];
  const upright = routes.flatMap(({ points }) =>
    segmentsOf(points).filter(([a, b]) => same(a.x, b.x)),
  );
  const nets = new Map<string, { route: Route; points: Point[] }[]>();
  for (const r of routes) {
    if (r.route.edge.note) nets.set(r.route.net, [...(nets.get(r.route.net) ?? []), r]);
  }
  for (const [net, members] of nets) {
    const { note, kind } = members[0]!.route.edge;
    const w = noteWidth(note!);
    const spot = spots.get(net);
    let center: Point;
    if (spot) {
      const { points } = members.find((m) => m.route === spot.route)!;
      const y = frame.line(spot.channel, net);
      const on = noteLine(spot, points, y);
      if (on) {
        const [lo, hi] = [Math.min(on[0].x, on[1].x), Math.max(on[0].x, on[1].x)];
        center = { x: bestX(lo, hi, w, y, upright), y };
      } else center = { x: Math.min(points[0]!.x, frame.width - w / 2 - 6), y };
    } else {
      // Straight across a gutter, which is wide enough for it.
      const [a, b] = [members[0]!.points[0]!, members[0]!.points.at(-1)!];
      center = { x: (a.x + b.x) / 2 - 3, y: a.y };
    }
    notes.push({
      text: note!,
      kind,
      edges: members.map((m) => m.route.edge.id),
      x: center.x - w / 2,
      y: center.y - NOTE_HEIGHT / 2,
      w,
      h: NOTE_HEIGHT,
    });
  }
  return notes;
}

/** The place on a line where a note covers the fewest lines that cross, nearest the middle. */
function bestX(lo: number, hi: number, w: number, y: number, upright: Segment[]): number {
  const middle = (lo + hi) / 2;
  let best = middle;
  let least = Infinity;
  for (let x = lo + w / 2 + 10; x <= hi - w / 2 - 10; x += 4) {
    const box = { x: x - w / 2 - 12, y: y - NOTE_HEIGHT / 2, w: w + 24, h: NOTE_HEIGHT };
    const cost = upright.filter((s) => crosses(s, box)).length * 1000 + Math.abs(x - middle);
    if (cost < least) [best, least] = [x, cost];
  }
  return best;
}

/**
 * Puts the name of each lane at the left, or right of a line that would run through it there. Returns by how much the
 * lanes are too narrow for that.
 */
function placeTitles(input: FlowInput, grid: Grid, frame: Frame, lines: Point[][]): number {
  const used = [...new Set(grid.rows)];
  const { lanes } = frame;
  const segments = lines.flatMap(segmentsOf);
  let missing = 0;
  used.forEach((index, i) => {
    const text = input.lanes[index]!;
    if (!text) return;
    const lane = lanes[i]!;
    const free = (x: number) => {
      const box = titleBox(text, x, lane.y);
      return !segments.some((s) => crosses(s, { ...box, x: box.x - 6, w: box.w + 12 }));
    };
    let x = PANEL.padding;
    while (!free(x)) x += 8;
    lane.title = { ...titleBox(text, x, lane.y), text };
    missing = Math.max(missing, x + lane.title.w + 12 - (lane.x + lane.w));
  });
  return missing;
}

// ── The whole ─────────────────────────────────────────────────────────────────

/**
 * Uses the room of a wide frame: the gaps between the columns grow, the narrowest first, so that they become even. The
 * channel beside the starts belongs to the first gap.
 */
function widenGutters(
  grid: Grid,
  channels: Map<string, Channel>,
  gutters: number[],
  free: number,
  starts: boolean,
) {
  const beside = PANEL.gap + (channels.get(STARTS)?.size ?? 0);
  const columns = Array.from({ length: grid.cols - 1 }, (_, i) => i + 1);
  const gaps = starts ? [0, ...columns] : columns;
  const gapAt = (c: number) => gutters[c]! + (c === 0 ? beside : 0);
  while (free > 0.5) {
    const least = Math.min(...gaps.map(gapAt));
    if (least >= GUTTER_MAX) break;
    const narrow = gaps.filter((c) => gapAt(c) < least + 0.01);
    const next = Math.min(GUTTER_MAX, ...gaps.filter((c) => !narrow.includes(c)).map(gapAt));
    const more = Math.min(next - least, free / narrow.length);
    for (const c of narrow) gutters[c]! += more;
    free -= more * narrow.length;
  }
}

/** Lays the flow out. The gutters grow until it is `fill` wide, as far as that looks well. */
export function layoutFlow(input: FlowInput, fill = 0): FlowLayout {
  const grid = makeGrid(input);
  const routes = routeAll(input, grid);
  const spots = noteSpots(routes, grid);
  const channels = makeChannels(routes, spots);
  const gutters = gutterWidths(grid, channels, routes);

  // Every node gets the width of the widest one, if there is room for it.
  const widest = columnWidth([...input.starts, ...input.steps]);
  const even = placeFrame(input, grid, channels, gutters, widest).width <= fill;
  const place = () => placeFrame(input, grid, channels, gutters, even ? widest : 0);
  let frame = place();
  const widen = () => {
    widenGutters(grid, channels, gutters, fill - frame.width, input.starts.length > 0);
    frame = place();
  };
  widen();

  let lines: { route: Route; points: Point[] }[] = [];
  const draw = () => {
    const ports = placePorts(routes, frame);
    lines = routes.map((route) => ({ route, points: pointsOf(route, ports.get(route)!, frame) }));
  };
  draw();
  const crossings = () => {
    draw();
    return countCrossings(lines);
  };
  untangle([...channels.values()], crossings);
  if (shareStartTracks(channels, lines)) {
    frame = place();
    widen();
    // The other channels keep their order, since the heights of the lines come from them.
    untangle([channels.get(STARTS)!], crossings);
  }
  // A note longer than its line makes a gutter under the line wider.
  for (const [net, spot] of spots) {
    const line = lines.find((l) => l.route === spot.route)!;
    const on = noteLine(spot, line.points, frame.line(spot.channel, net));
    const missing = on ? noteWidth(spot.route.edge.note!) + 24 - lengthOf([...on]) : 0;
    if (missing <= 0) continue;
    // The first gutter right of where the line begins, which is the one beside the starts for a line from there.
    gutters[Math.min(grid.cols, Math.ceil(spot.lo / 2))]! += missing;
    frame = place();
    draw();
  }

  const short = placeTitles(
    input,
    grid,
    frame,
    lines.map((l) => l.points),
  );
  if (short > 0) {
    gutters[grid.cols]! += short;
    frame = place();
    draw();
    placeTitles(
      input,
      grid,
      frame,
      lines.map((l) => l.points),
    );
  }
  return {
    width: Math.ceil(frame.width),
    height: Math.ceil(frame.height),
    lanes: frame.lanes,
    nodes: [...frame.nodes.values()],
    edges: joinNets(lines),
    notes: placeNotes(spots, lines, frame),
  };
}

/** An SVG path with rounded corners. */
export function pathOf(points: Point[], radius = 8): string {
  const [first, ...rest] = points;
  if (!first) return '';
  let d = `M${round(first.x)} ${round(first.y)}`;
  rest.forEach((p, i) => {
    const before = points[i]!;
    const after = rest[i + 1];
    if (!after) {
      d += `L${round(p.x)} ${round(p.y)}`;
      return;
    }
    const r = Math.min(radius, lengthOf([before, p]) / 2, lengthOf([p, after]) / 2);
    const a = toward(p, before, r);
    const b = toward(p, after, r);
    d += `L${round(a.x)} ${round(a.y)}Q${round(p.x)} ${round(p.y)} ${round(b.x)} ${round(b.y)}`;
  });
  return d;
}

const round = (n: number) => Math.round(n * 10) / 10;

const toward = (from: Point, to: Point, by: number): Point => ({
  x: from.x + Math.sign(to.x - from.x) * by,
  y: from.y + Math.sign(to.y - from.y) * by,
});
