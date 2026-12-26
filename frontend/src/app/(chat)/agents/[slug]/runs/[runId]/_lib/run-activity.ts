/**
 * What a run did, for its Activity, Result and Changes: the calls in groups by what the agent was at,
 * the lines a filter and a search leave, the files it edited and its last answer. Everything here is
 * read from the run's entries; a group whose work nothing names has no title.
 */
import { knownStepOf, type AcpToolCall, type DiffLine, type Entry, type Step } from './run-view';

type Of<T extends Entry['type']> = Extract<Entry, { type: T }>;
type TextEntry = Of<'text'>;

/** One line of the activity. */
export type Line =
  /** A call, or a finished thought, with the calls that its subagent or program made. */
  | { type: 'call'; step: Step; nested: Step[] }
  /** What the agent is thinking now. */
  | { type: 'thinking'; step: Step }
  | { type: 'text'; entry: TextEntry }
  | { type: 'notice'; entry: Of<'notice'> };

export interface Group {
  type: 'group';
  id: string;
  /** The plan item the agent was at, or its own words before the first call. Null when it said neither. */
  title: string | null;
  /** The agent's words that opened it. */
  opener: TextEntry | null;
  /** What to show of those words over the lines: what the title leaves out. Empty when it says all. */
  said: string;
  lines: Line[];
}

/** A group, or what stands on its own between groups: a message, the agent's words, a notice. */
export type Block =
  Group | { type: 'message'; entry: Of<'message'> } | { type: 'line'; line: Line };

export const lineKey = (line: Line) =>
  line.type === 'call' || line.type === 'thinking' ? line.step.id : line.entry.id;
export const blockKey = (block: Block) =>
  block.type === 'group'
    ? block.id
    : block.type === 'message'
      ? block.entry.id
      : lineKey(block.line);

/** A thought is no call: it is not counted, and no filter but "all" shows it. */
const isCall = (step: Step) => step.kind !== 'think';

/** The calls of some lines, those made inside a subagent or a program included. */
const callsIn = (lines: Line[]): Step[] =>
  lines.flatMap((l) => (l.type === 'call' ? [l.step, ...l.nested] : [])).filter(isCall);

// ── What went wrong ──────────────────────────────────────────────────────────

export interface Problem {
  kind: 'time' | 'failed' | 'denied';
  /** In a word or two: "out of time", "exit 1", "Blocked api.example.com". */
  words: string;
}

/** The harnesses say it on a line of its own, before or after what the command wrote. */
const OUT_OF_TIME = /^command timed out\b/i;

function ranOutOfTime(step: Step): boolean {
  if (step.status !== 'failed' || step.kind !== 'execute') return false;
  const lines = (step.output ?? '').split('\n').filter((l) => l.trim());
  return [lines[0], lines[1], lines.at(-1)].some((l) => l && OUT_OF_TIME.test(l.trim()));
}

const problems = new WeakMap<Step, Problem | null>();

/** What is wrong with a call; null for one that went well or still runs. */
export function problemOf(step: Step): Problem | null {
  const known = problems.get(step);
  if (known !== undefined) return known;
  const problem: Problem | null =
    step.status === 'denied'
      ? { kind: 'denied', words: step.policy?.reason || 'Blocked by policy' }
      : ranOutOfTime(step)
        ? { kind: 'time', words: 'out of time' }
        : step.status === 'failed'
          ? { kind: 'failed', words: step.exitCode ? `exit ${step.exitCode}` : 'failed' }
          : null;
  problems.set(step, problem);
  return problem;
}

// ── Groups ───────────────────────────────────────────────────────────────────

/** The longest a title is before it ends at its first sentence. */
const TITLE_MAX = 90;

/** The agent's words as a title: its first line without markdown, and of a long one its first sentence. */
export function titleOf(text: string): string {
  const line =
    text
      .split('\n')
      .map((l) => l.trim())
      .find((l) => l && !/^(```|---|\|)/.test(l)) ?? '';
  const plain = line
    .replace(/^(#{1,6}|[-*+>]|\d+\.)\s+/, '')
    .replace(/!?\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/(\*\*|__|`)/g, '')
    .trim();
  if (plain.length <= TITLE_MAX) return plain;
  return /^.{12,}?[.!?](?=\s)/.exec(plain)?.[0] ?? plain;
}

/** The words after a title that is their start; all of them when markdown sets the two apart. */
function afterTitle(title: string | null, text: string): string {
  const words = text.trim();
  if (title && words.startsWith(title)) return words.slice(title.length).trim();
  return title && words.replace(/(\*\*|__|`)/g, '') === title ? '' : words;
}

/** The item a plan says the agent is at. With none or several, it does not say. */
function activeItem(entry: Of<'plan'>): string | null {
  const active = entry.plan.items.filter((i) => i.status === 'active');
  return active.length === 1 ? active[0]!.text || null : null;
}

/**
 * The entries in time order, in groups. While the agent's plan names the one item it is at, the calls
 * belong to that item. Otherwise the agent's words open a group for the calls after them. A message of
 * a person, a trigger or another agent stands between groups, so that folding one never hides it, and so
 * do an error and words that no call follows.
 */
export function blocksOf(entries: Entry[]): Block[] {
  const calls = new Map(entries.flatMap((e) => (e.type === 'call' ? [[e.call.id, e.call]] : [])));
  /** The outermost call that a call was made in, when the run recorded one. */
  const outerOf = (call: AcpToolCall): AcpToolCall | null => {
    const parent = calls.get(call.meta?.parentId ?? '');
    return parent && parent !== call ? (outerOf(parent) ?? parent) : null;
  };
  const nested = new Map<string, Step[]>();

  const blocks: Block[] = [];
  const alone = (line: Line) => blocks.push({ type: 'line', line });
  let group: Group | null = null;
  let item: string | null = null;
  /** Words that open a group once a call follows them. */
  let words: TextEntry | null = null;

  const close = () => {
    if (words) alone({ type: 'text', entry: words });
    words = null;
    if (!group) return;
    const { lines, opener } = group;
    const last = lines.findLastIndex((l) => l.type !== 'text');
    const rest = lines.splice(last + 1);
    if (callsIn(lines).length > 0) blocks.push(group);
    else {
      if (opener) alone({ type: 'text', entry: opener });
      lines.forEach(alone);
    }
    rest.forEach(alone);
    group = null;
  };
  const add = (line: Line) => {
    if (!group) {
      const title = item ?? (words ? titleOf(words.text) || null : null);
      group = {
        type: 'group',
        id: `g-${words?.id ?? lineKey(line)}`,
        title,
        opener: words,
        said: words ? afterTitle(title, words.text) : '',
        lines: [],
      };
      words = null;
    }
    group.lines.push(line);
  };

  for (const e of entries) {
    switch (e.type) {
      case 'message':
        close();
        blocks.push({ type: 'message', entry: e });
        break;
      case 'plan': {
        const next = activeItem(e);
        if (next !== item) close();
        item = next;
        break;
      }
      case 'text':
        if (!e.text.trim()) break;
        if (item) add({ type: 'text', entry: e });
        else {
          close();
          words = e;
        }
        break;
      case 'notice':
        if (e.tone === 'error' || !group) {
          close();
          alone({ type: 'notice', entry: e });
        } else add({ type: 'notice', entry: e });
        break;
      case 'call': {
        const outer = outerOf(e.call);
        if (outer) {
          nested.get(outer.id)?.push(knownStepOf(e.call));
          break;
        }
        const step = knownStepOf(e.call);
        const line: Line =
          step.kind === 'think' && step.status === 'running'
            ? { type: 'thinking', step }
            : { type: 'call', step, nested: [] };
        if (line.type === 'call') nested.set(step.id, line.nested);
        add(line);
      }
    }
  }
  close();
  return blocks;
}

/** Whether two lines draw the same: steps and entries keep their identity while they do not change. */
export function isSameLine(a: Line, b: Line): boolean {
  if (a.type === 'call')
    return (
      b.type === 'call' &&
      a.step === b.step &&
      a.nested.length === b.nested.length &&
      a.nested.every((s, i) => s === b.nested[i])
    );
  if (a.type === 'thinking') return b.type === 'thinking' && a.step === b.step;
  return a.type === b.type && 'entry' in b && a.entry === b.entry;
}

export const isSameGroup = (a: Group, b: Group): boolean =>
  a.id === b.id &&
  a.title === b.title &&
  a.opener === b.opener &&
  a.said === b.said &&
  a.lines.length === b.lines.length &&
  a.lines.every((l, i) => isSameLine(l, b.lines[i]!));

export interface GroupFacts {
  calls: number;
  problems: number;
  /** From the start of its first call to the end of its last, by the server's clock. */
  spanMs: number | null;
}

export function factsOf(lines: Line[]): GroupFacts {
  const calls = callsIn(lines);
  const starts = calls.flatMap((s) => s.call.startedAt ?? []);
  const ends = calls.flatMap((s) => s.call.endedAt ?? []);
  return {
    calls: calls.length,
    problems: calls.filter(problemOf).length,
    spanMs:
      starts.length && ends.length ? Math.max(0, Math.max(...ends) - Math.min(...starts)) : null,
  };
}

// ── Filters and the search ───────────────────────────────────────────────────

export const FILTERS = ['all', 'edits', 'commands', 'problems', 'messages'] as const;
export type Filter = (typeof FILTERS)[number];

/** How many of each the run has. `all` counts the calls; a message is anything said, by whomever. */
export function countsOf(entries: Entry[]): Record<Filter, number> {
  const counts = { all: 0, edits: 0, commands: 0, problems: 0, messages: 0 };
  for (const e of entries) {
    if (e.type === 'message' || (e.type === 'text' && e.text.trim())) counts.messages++;
    if (e.type !== 'call') continue;
    const step = knownStepOf(e.call);
    if (!isCall(step)) continue;
    counts.all++;
    if (step.kind === 'edit') counts.edits++;
    if (step.kind === 'execute') counts.commands++;
    if (problemOf(step)) counts.problems++;
  }
  return counts;
}

const PASSES: Record<Filter, (step: Step) => boolean> = {
  all: () => true,
  edits: (s) => s.kind === 'edit',
  commands: (s) => s.kind === 'execute',
  problems: (s) => problemOf(s) !== null,
  messages: () => false,
};

const searched = new WeakMap<object, string>();
/** The text a search looks through, made once for each object. */
function textOf(of: object, make: () => (string | undefined)[]): string {
  const known = searched.get(of) ?? make().filter(Boolean).join('\n').toLowerCase();
  searched.set(of, known);
  return known;
}

const stepText = (s: Step) =>
  textOf(s, () => [
    s.verb,
    s.target,
    s.command,
    s.output,
    ...(s.diffs ?? []).flatMap((d) => [d.path, ...(d.lines ?? []).map((l) => l.text)]),
  ]);

/** The blocks a filter and a search leave. A call inside another is then a line of its own. */
export function filterBlocks(blocks: Block[], filter: Filter, search: string): Block[] {
  const query = search.trim().toLowerCase();
  if (filter === 'all' && !query) return blocks;
  const said = filter === 'all' || filter === 'messages';
  const keepStep = (s: Step) =>
    PASSES[filter](s) && (isCall(s) || filter === 'all') && stepText(s).includes(query);
  const keepLine = (line: Line): Line[] => {
    if (line.type === 'call')
      return [line.step, ...line.nested]
        .filter(keepStep)
        .map((step) => ({ type: 'call', step, nested: [] }));
    if (line.type === 'thinking') return filter === 'all' && keepStep(line.step) ? [line] : [];
    const { entry } = line;
    const wanted = line.type === 'text' ? said : filter === 'all';
    return wanted && textOf(entry, () => [entry.text]).includes(query) ? [line] : [];
  };
  return blocks.flatMap((block): Block[] => {
    if (block.type === 'line') return keepLine(block.line).map((line) => ({ type: 'line', line }));
    if (block.type === 'message') {
      const { entry } = block;
      const text = textOf(entry, () => [
        entry.text,
        entry.author.name,
        entry.event?.actor.name,
        entry.event?.object.label,
        entry.event?.quote,
      ]);
      return said && text.includes(query) ? [block] : [];
    }
    const opener = block.opener ? keepLine({ type: 'text', entry: block.opener }) : [];
    const lines = block.lines.flatMap(keepLine);
    // What was said reads as a conversation, without the work between.
    if (filter === 'messages') return [...opener, ...lines].map((line) => ({ type: 'line', line }));
    if (!lines.length && !opener.length) return [];
    // The title may be all that a search found, so its group says the words that it is from.
    return [{ ...block, lines, said: opener.length && query ? block.opener!.text : '' }];
  });
}

// ── Files ────────────────────────────────────────────────────────────────────

export interface ChangedFile {
  path: string;
  /** Lines the edits added and took out. An edit of an edit counts twice. */
  added: number;
  removed: number;
  /** What became of the file, when the harness says so. */
  change?: 'add' | 'delete';
  /** The edits in the order they were made; `lines` is null for one recorded without its text. */
  edits: { id: string; lines: DiffLine[] | null }[];
}

/** The files the agent edited, one entry each, in the order it first did. A failed edit changed none. */
export function changedFiles(entries: Entry[]): ChangedFile[] {
  const files = new Map<string, ChangedFile>();
  for (const e of entries) {
    if (e.type !== 'call') continue;
    const step = knownStepOf(e.call);
    if (step.kind !== 'edit' || step.status !== 'done') continue;
    step.diffs?.forEach((d, i) => {
      const file = files.get(d.path) ?? { path: d.path, added: 0, removed: 0, edits: [] };
      file.added += d.added;
      file.removed += d.removed;
      file.edits.push({ id: `${step.id}-${i}`, lines: d.lines });
      if (d.change === 'delete' || (d.change === 'add' && !files.has(d.path)))
        file.change = d.change;
      files.set(d.path, file);
    });
  }
  return [...files.values()];
}

/** A path as its file name and its folder. */
export function splitPath(path: string): { name: string; dir: string } {
  const i = path.lastIndexOf('/');
  return i < 0 ? { name: path, dir: '' } : { name: path.slice(i + 1), dir: path.slice(0, i) };
}

// ── The result ───────────────────────────────────────────────────────────────

export interface Answer {
  text: string;
  /** Nothing was done after it. The last words of a run cut short are not its answer. */
  final: boolean;
}

/** The agent's last words, whole. Null when it said nothing. */
export function answerOf(entries: Entry[]): Answer | null {
  let final = true;
  for (const e of [...entries].reverse()) {
    if (e.type === 'text' && e.text.trim()) return { text: e.text, final };
    // A message it has not answered yet makes the words before it no answer to it.
    if ((e.type === 'call' && isCall(knownStepOf(e.call))) || e.type === 'message') final = false;
  }
  return null;
}

/** The last error the run recorded, with the backend's own wording. */
export function lastError(entries: Entry[]): { text: string; detail?: string } | null {
  const error = entries.findLast(
    (e): e is Of<'notice'> => e.type === 'notice' && e.tone === 'error' && !!e.text,
  );
  return error ? { text: error.text, ...(error.detail ? { detail: error.detail } : {}) } : null;
}
