/**
 * The run page's view of one run. Tool calls take the shape ACP gives them (kind, title, content
 * and the harness's tool name), and `stepOf` turns any harness's call into one step type, so the
 * page renders Claude Code, Codex and Evo Harness runs the same way. `toRunView` builds it.
 */
import type { IconName } from '@keelgate/hades';
import type {
  Mention,
  ReasoningEffort,
  RunSender,
  RunSource,
  TriggerKind,
  RunPlugin,
} from '@keelgate/shared/api';
import { PROVIDER_NAME } from '@keelgate/components';
import { FRAMEWORK_LABELS } from '@keelgate/shared/agent-frameworks';
import type { RunState } from '../_types';

/** The harness's display name: "Claude Code", or the raw id for one the page does not know. */
export const harnessLabel = (harness: string): string => FRAMEWORK_LABELS[harness] ?? harness;

/** ACP `tool_call.kind`. */
export type AcpKind =
  | 'read'
  | 'edit'
  | 'delete'
  | 'move'
  | 'search'
  | 'execute'
  | 'think'
  | 'fetch'
  | 'switch_mode'
  | 'other';

/** What policy decided for a call the edge checked. */
interface PolicyDecision {
  allowed: boolean;
  /** The scope the call needed, when known. */
  scope: string;
  /** The grant that allowed it, or what was refused. */
  reason: string;
}

/** A tool call in ACP's shape, with the times and policy decision the platform adds. */
export interface AcpToolCall {
  id: string;
  kind: AcpKind;
  title: string;
  status: 'in_progress' | 'completed' | 'failed';
  rawInput?: Record<string, unknown>;
  /** Text content, or the command output for an execute call. */
  output?: string;
  exitCode?: number;
  /** ACP diff content: Claude Code and Evo send the text. */
  diffs?: { path: string; oldText: string | null; newText: string }[];
  /** Codex sends a file change's path and kind without its text. */
  changes?: { path: string; kind: 'add' | 'update' | 'delete' }[];
  /** Browser time (ms) from which a call still running is counted. */
  since?: number;
  meta?: {
    /** The harness's own tool name, such as `Bash` or `mcp__github__get_pull_request`. */
    toolName?: string;
    /** Set on a call made inside a subagent, or by a program of Evo's `run_code`. */
    parentId?: string;
  };
  /** The recorded result was cut; `originalBytes` is its full size. */
  truncated?: { originalBytes?: number };
  /** Server times (ms) of the call and its result. */
  startedAt?: number;
  endedAt?: number;
  policy?: PolicyDecision;
}

export type StepKind =
  | 'read'
  | 'edit'
  | 'execute'
  | 'search'
  | 'fetch'
  | 'think'
  | 'mcp'
  | 'subagent'
  | 'sandbox'
  | 'other';

interface DiffLine {
  kind: 'add' | 'del' | 'ctx';
  text: string;
}

interface FileDiff {
  path: string;
  added: number;
  removed: number;
  /** Null when the harness recorded the change without its text. */
  lines: DiffLine[] | null;
}

/** One call, ready to draw: what it was, its one-line summary and the detail behind it. */
export interface Step {
  id: string;
  kind: StepKind;
  verb: string;
  /** The object of the verb: a path, a command, a pattern, an MCP tool. */
  target: string;
  status: 'running' | 'done' | 'failed' | 'denied';
  durationMs: number | null;
  /** Browser time (ms) from which a running step is counted. */
  since?: number;
  command?: string;
  output?: string;
  exitCode?: number;
  /** The first line of a failure that says why, skipping an `Exit code N` header. */
  errorLine?: string;
  diffs?: FileDiff[];
  mcp?: { server: string; tool: string; args: Record<string, unknown> };
  policy?: PolicyDecision;
  truncated?: AcpToolCall['truncated'];
  call: AcpToolCall;
}

export interface Plan {
  items: { text: string; status: 'done' | 'active' | 'pending' }[];
}

/** Who did what to which object, and a preview of that object, for a trigger's message. */
export interface TriggerEventSummary {
  /** Who caused it: a person, a bot such as GitHub Actions, or the platform itself. */
  actor: {
    name: string;
    kind: 'person' | 'bot' | 'system';
    icon?: IconName;
    url?: string;
    /** The account's id in the outside system. Never shown. */
    external_id?: string;
  };
  /** "commented on", "opened", "failed on". */
  verb: string;
  object: { label: string; url?: string };
  /** Words a person wrote, such as a comment or an issue body. */
  quote?: string;
  /** The object as a link preview: its title and a few facts. */
  unfurl?: {
    icon: IconName;
    title: string;
    meta: string[];
    /** Lines added and removed, shown in the diff colours after the facts. */
    diff?: { added: number; removed: number };
    status?: { label: string; tone?: 'ok' | 'bad' };
  };
}

/** How a trigger's message reached the run. */
export interface TriggerOrigin {
  via?: TriggerKind;
  provider?: RunSource['provider'];
}

export type Entry =
  | {
      type: 'message';
      id: string;
      /** Local time the message arrived, as "09:14". */
      time: string;
      /** `unrecorded` marks a person's message from before senders were recorded; it has no name. */
      author: {
        kind: 'person' | 'agent' | 'trigger';
        name: string;
        unrecorded?: boolean;
        /** Who caused the delivery that started the run: the matched person, or the outside account. */
        /** A platform principal's id. */
        id?: string;
        sender?: {
          name: string;
          match: RunSender['match'];
          /** The matched user, or the outside account for an unmatched sender. */
          key: string;
          /** The account's id in the outside system. Never shown. */
          externalId: string;
          /** The run records no name for the account; `name` is a phrase for its provider. */
          unnamed?: true;
        };
      } & TriggerOrigin;
      text: string;
      /** What the message tags. */
      mentions?: Mention[] | undefined;
      /** A trigger_message: a trigger that sent this to a run already working. */
      joined?: boolean;
      /** The event behind a trigger's message, as its adapter recorded it. */
      event?: TriggerEventSummary;
      /** Why sending it from this page failed. */
      error?: string;
    }
  | { type: 'text'; id: string; text: string; streaming?: boolean }
  | { type: 'plan'; id: string; plan: Plan }
  | { type: 'call'; id: string; call: AcpToolCall }
  | {
      type: 'notice';
      id: string;
      text: string;
      tone?: 'error';
      detail?: string;
      /** Long text behind a button, such as the end of a setup script's output. */
      output?: string;
    };

export interface QueuedMessage {
  id: string;
  text: string;
}

export interface RunView {
  id: string;
  summary: string;
  agent: { name: string; slug: string };
  /** The agent's harness id, such as `claude-code`; empty until known. */
  harness: string;
  model: string;
  /** The effort the run started with; absent is the model's default. */
  effort?: ReasoningEffort;
  /** Someone chose the model or effort for this run. */
  modelChosen?: boolean;
  /** Absent until the stream or the run record reports one. */
  state?: RunState;
  /** ISO time the run started, and when an ended run ended. */
  startedAt: string;
  endedAt?: string;
  /** The agent that went on with the run's work last; the page sets it from the run's chain. */
  handedTo?: string;
  /** Elapsed time; the page sets it from the clock for a live run. */
  durationMs: number;
  sources: RunSource[];
  /** The person a delegated run acts for, with their access. */
  actingFor?: string;
  spend: { usd: number; limitUsd: number | null };
  traceUrl: string | null;
  entries: Entry[];
  queued: QueuedMessage[];
  /** What the agent is doing now, for the composer's status strip. */
  activity?: string;
  /** What the platform recorded about the run, beside the conversation. */
  record?: RunRecord;
  /** The budget that stopped a budget_exhausted run: whose, its limit and its reset. */
  budgetStop?: { whose: string; limitUsd: number; resets: string };
}

/** Facts the API records: run usage, the sandbox the run started, the agent's connectors. */
interface RunRecord {
  requests: number;
  /** Uncached input, output, and cached input (read and written) tokens. */
  inputTokens: number;
  outputTokens: number;
  cachedTokens: number;
  sandbox?: { image: string; environment: string };
  connectors: { connection: string; actions: string[] }[];
  /** The bundles the run started with, in the agent's order. */
  bundles: RunBundleView[];
  /** The run's skills could not be loaded, so it started with none; the bundles carry no skills. */
  skillsUnavailable: boolean;
  /** The plugins it started with, those of its repositories included; absent in older runs. */
  plugins?: RunPluginView[];
}

/** A plugin of the run with the skills it brought. */
export interface RunPluginView {
  plugin: RunPlugin;
  skills: RunSkillView[];
}

/** A skill delivered to the run, at the commit its Marketplace resolved to when the run started. */
export interface RunSkillView {
  /** Absent when usage is unavailable, null for an untracked harness. */
  invocations?: number | null;
  name: string;
  marketplace: string;
  path: string;
  /** Null when the skill was not delivered. */
  commit: string | null;
  /**
   * Why the skill was not delivered: `marketplace_unavailable`, `skill_unavailable`, `too_large`,
   * `invalid_name`, `invalid_path` or `duplicate_name`.
   */
  reason?: string;
}

export interface RunBundleView {
  name: string;
  slug: string;
  skills: RunSkillView[];
}

// ── Steps from ACP calls ─────────────────────────────────────────────────────

const WORKSPACE = /^\/workspaces\/[^/]+\//;

/** A path relative to the run's workspace, which every call repeats otherwise. */
function shortPath(path: string): string {
  return path.replace(WORKSPACE, '');
}

/** The first line of a multi-line value, with an ellipsis when more follows. */
function firstLine(text: string): string {
  const lines = text.split('\n');
  return lines.length > 1 ? `${lines[0]} …` : text;
}

const SUBAGENT_TOOLS = new Set(['Task', 'Agent', 'task', 'spawnAgent']);

/** Splits `mcp__server__tool`, the name Claude Code and the legacy events give an MCP call. */
function mcpName(call: AcpToolCall): { server: string; tool: string } | null {
  const name = call.meta?.toolName ?? '';
  const m = /^mcp__([^_]+(?:_[^_]+)*?)__(.+)$/.exec(name);
  if (m?.[1] && m[2]) return { server: m[1], tool: m[2] };
  const server = call.rawInput?.server;
  const tool = call.rawInput?.tool;
  if (typeof server === 'string' && typeof tool === 'string') return { server, tool };
  return null;
}

function stepKind(call: AcpToolCall): StepKind {
  const mcp = mcpName(call);
  if (mcp) return mcp.server === 'runtime' && mcp.tool === 'provision_sandbox' ? 'sandbox' : 'mcp';
  if (SUBAGENT_TOOLS.has(call.meta?.toolName ?? '')) return 'subagent';
  switch (call.kind) {
    case 'delete':
    case 'move':
      return 'edit';
    case 'switch_mode':
      return 'other';
    default:
      return call.kind;
  }
}

const VERBS: Record<StepKind, [running: string, done: string]> = {
  read: ['Reading', 'Read'],
  edit: ['Editing', 'Edited'],
  execute: ['Running', 'Ran'],
  search: ['Searching', 'Searched'],
  fetch: ['Fetching', 'Fetched'],
  think: ['Thinking', 'Thought'],
  mcp: ['Calling', 'Called'],
  subagent: ['Subagent', 'Subagent'],
  sandbox: ['Starting sandbox', 'Sandbox ready'],
  // An unnamed call's title already says what it did.
  other: ['', ''],
};

/** A non-empty string value, or undefined. */
export const str = (v: unknown): string | undefined => (typeof v === 'string' && v ? v : undefined);

/** The title without the harness's leading verb ("Run ", "Read ", "Search "). */
function titleObject(title: string): string {
  return title.replace(/^(Run|Read|Search|Searched|Edit|Write|Fetch|Grep|Glob|List)\s+/i, '');
}

function targetOf(kind: StepKind, call: AcpToolCall): string {
  const input = call.rawInput ?? {};
  switch (kind) {
    case 'read':
    case 'edit': {
      const path =
        str(input.file_path) ??
        str(input.filePath) ??
        str(input.path) ??
        call.diffs?.[0]?.path ??
        call.changes?.[0]?.path;
      return shortPath(path ?? titleObject(call.title));
    }
    case 'execute':
      // Codex records some commands with an empty `command`; its title still names them.
      return firstLine(str(input.command) ?? titleObject(call.title));
    case 'search':
      return str(input.pattern) ?? str(input.query) ?? titleObject(call.title);
    case 'fetch':
      return str(input.url) ?? titleObject(call.title);
    case 'subagent':
      return str(input.description) ?? str(input.prompt)?.split('\n')[0] ?? call.title;
    case 'sandbox':
      return [str(input.image), str(input.size)].filter(Boolean).join(', ');
    case 'mcp': {
      const mcp = mcpName(call);
      return mcp ? `${mcp.server}, ${mcp.tool}` : call.title;
    }
    default:
      return call.title;
  }
}

/** Past this many cells the line diff is skipped and only the line counts are shown. */
const DIFF_CELLS = 250_000;

/** Unified lines of an ACP diff (whole-file before and after), with two lines of context. */
function fileDiff(d: { path: string; oldText: string | null; newText: string }): FileDiff {
  const a = d.oldText === null ? [] : d.oldText.split('\n');
  const b = d.newText.split('\n');
  if (a.length * b.length > DIFF_CELLS)
    return { path: shortPath(d.path), added: b.length, removed: a.length, lines: null };
  // Longest common subsequence table; edited files here are small.
  const lcs = Array.from({ length: a.length + 1 }, () => new Array<number>(b.length + 1).fill(0));
  for (let i = a.length - 1; i >= 0; i--)
    for (let j = b.length - 1; j >= 0; j--)
      lcs[i]![j] =
        a[i] === b[j] ? lcs[i + 1]![j + 1]! + 1 : Math.max(lcs[i + 1]![j]!, lcs[i]![j + 1]!);
  const all: DiffLine[] = [];
  let i = 0;
  let j = 0;
  while (i < a.length || j < b.length) {
    if (i < a.length && j < b.length && a[i] === b[j]) {
      all.push({ kind: 'ctx', text: a[i]! });
      i++;
      j++;
    } else if (j < b.length && (i >= a.length || lcs[i]![j + 1]! >= lcs[i + 1]![j]!)) {
      all.push({ kind: 'add', text: b[j]! });
      j++;
    } else {
      all.push({ kind: 'del', text: a[i]! });
      i++;
    }
  }
  const near = (k: number) => all.slice(Math.max(0, k - 2), k + 3).some((l) => l.kind !== 'ctx');
  return {
    path: shortPath(d.path),
    added: all.filter((l) => l.kind === 'add').length,
    removed: all.filter((l) => l.kind === 'del').length,
    lines: all.filter((l, k) => l.kind !== 'ctx' || near(k)),
  };
}

function errorLineOf(output: string): string {
  return (
    output
      .split('\n')
      .map((l) => l.trim())
      .find((l) => l && !/^Exit code \d+$/.test(l)) ?? ''
  );
}

export function stepOf(call: AcpToolCall): Step {
  const kind = stepKind(call);
  const running = call.status === 'in_progress';
  const status: Step['status'] =
    call.policy && !call.policy.allowed
      ? 'denied'
      : running
        ? 'running'
        : call.status === 'failed'
          ? 'failed'
          : 'done';
  const [runningVerb, doneVerb] = VERBS[kind];
  const mcp = kind === 'mcp' ? mcpName(call) : null;
  const diffs =
    call.diffs?.map(fileDiff) ??
    call.changes?.map((c) => ({
      path: shortPath(c.path),
      added: 0,
      removed: 0,
      lines: null,
    }));
  return {
    id: call.id,
    kind,
    verb: running ? runningVerb : doneVerb,
    target: targetOf(kind, call),
    status,
    durationMs:
      call.endedAt === undefined || call.startedAt === undefined
        ? null
        : Math.max(0, call.endedAt - call.startedAt),
    ...(kind === 'execute'
      ? { command: str(call.rawInput?.command) ?? titleObject(call.title) }
      : call.meta?.toolName === 'run_code' && str(call.rawInput?.code)
        ? { command: str(call.rawInput?.code) }
        : {}),
    ...(call.output !== undefined ? { output: call.output } : {}),
    ...(call.exitCode !== undefined ? { exitCode: call.exitCode } : {}),
    ...(status === 'failed' && call.output ? { errorLine: errorLineOf(call.output) } : {}),
    ...(diffs ? { diffs } : {}),
    ...(mcp
      ? {
          mcp: {
            ...mcp,
            args: Object.fromEntries(
              Object.entries(call.rawInput ?? {}).filter(([k]) => k !== 'server' && k !== 'tool'),
            ),
          },
        }
      : {}),
    ...(call.policy ? { policy: call.policy } : {}),
    ...(call.truncated ? { truncated: call.truncated } : {}),
    ...(running && call.since !== undefined ? { since: call.since } : {}),
    call,
  };
}

// ── Timeline rows ────────────────────────────────────────────────────────────

/** What a reader skims past: reads, searches and thoughts, unless they failed. */
const QUIET: ReadonlySet<StepKind> = new Set(['read', 'search', 'think']);

export type Row =
  | { type: 'entry'; entry: Exclude<Entry, { type: 'call' }> }
  | { type: 'step'; step: Step; children: Step[] }
  /** One line that opens to its steps. A read or search joins it while it still runs. */
  | { type: 'quiet'; id: string; steps: Step[] }
  /** What the agent is thinking now. */
  | { type: 'thinking'; step: Step };

/** Whether two rows draw the same, so that the first can stay: steps and entries keep their identity. */
export function isSameRow(a: Row, b: Row): boolean {
  const same = (x: Step[], y: Step[]) => x.length === y.length && x.every((s, i) => s === y[i]);
  if (a.type === 'entry') return b.type === 'entry' && a.entry === b.entry;
  if (a.type === 'step')
    return b.type === 'step' && a.step === b.step && same(a.children, b.children);
  if (a.type === 'quiet') return b.type === 'quiet' && a.id === b.id && same(a.steps, b.steps);
  return b.type === 'thinking' && a.step === b.step;
}

/** The step of a call, made once: entries of calls that did not change are the same objects. */
const steps = new WeakMap<AcpToolCall, Step>();
function knownStepOf(call: AcpToolCall): Step {
  const known = steps.get(call) ?? stepOf(call);
  steps.set(call, known);
  return known;
}

/** Which fold a step can join: reads and searches that did not fail, or clean edits. */
function foldClass(step: Step): 'quiet' | 'edit' | null {
  if (QUIET.has(step.kind) && (step.status === 'done' || step.status === 'running')) return 'quiet';
  if (step.kind === 'edit' && step.status === 'done') return 'edit';
  return null;
}

/**
 * Fewest steps in a row that fold: one read, so that its row does not change when the next one
 * comes, or three edits (fewer edits read better whole).
 */
const FOLD_MIN = { quiet: 1, edit: 3 } as const;

/**
 * The timeline in time order. The calls of a subagent or a program nest under it, with those of a
 * program that a subagent ran. A read of the file the next step edits is part of that edit, and a
 * run of clean reads or clean edits folds into one line.
 * Nothing is hoisted: a failure stays where it happened.
 */
export function rowsOf(entries: Entry[]): Row[] {
  const children = new Map<string, Step[]>();
  const items: (Step | Exclude<Entry, { type: 'call' }>)[] = [];
  for (const e of entries) {
    if (e.type !== 'call') {
      items.push(e);
      continue;
    }
    const step = knownStepOf(e.call);
    const parent = e.call.meta?.parentId;
    if (parent) children.set(parent, [...(children.get(parent) ?? []), step]);
    else items.push(step);
  }
  const below = (id: string, seen = new Set<string>()): Step[] => {
    if (seen.has(id)) return [];
    seen.add(id);
    return (children.get(id) ?? []).flatMap((step) => [step, ...below(step.id, seen)]);
  };
  const absorbed = new Set<string>();
  items.forEach((item, i) => {
    const next = items[i + 1];
    if ('kind' in item && next && 'kind' in next && item.kind === 'read' && item.status === 'done')
      if (next.kind === 'edit' && next.target === item.target) absorbed.add(item.id);
  });
  const rows: Row[] = [];
  let fold: Step[] = [];
  let foldKind: 'quiet' | 'edit' | null = null;
  const flush = () => {
    const head = fold[0];
    if (head && foldKind && fold.length >= FOLD_MIN[foldKind])
      rows.push({ type: 'quiet', id: `q-${head.id}`, steps: fold });
    else for (const step of fold) rows.push({ type: 'step', step, children: [] });
    fold = [];
    foldKind = null;
  };
  for (const item of items) {
    if (!('kind' in item)) {
      flush();
      rows.push({ type: 'entry', entry: item });
      continue;
    }
    if (absorbed.has(item.id)) continue;
    if (item.kind === 'think' && item.status === 'running') {
      flush();
      rows.push({ type: 'thinking', step: item });
      continue;
    }
    const cls = foldClass(item);
    if (cls && (cls === foldKind || fold.length === 0)) {
      fold.push(item);
      foldKind = cls;
      continue;
    }
    flush();
    if (cls) {
      fold.push(item);
      foldKind = cls;
      continue;
    }
    rows.push({ type: 'step', step: item, children: below(item.id) });
  }
  flush();
  return rows;
}

/** One quiet step in words: "Read geo/route.go", "Thought for 6s". */
function quietStep(step: Step): string {
  if (step.kind !== 'think') return `${step.verb} ${step.target}`.trim();
  const ms = step.durationMs ?? 0;
  return ms >= 1000 ? `${step.verb} for ${formatSpan(ms)}` : step.verb;
}

/** What a folded line stands for: "Read 3 files, searched 2 times", with what runs now at its end. */
export function quietSummary(all: Step[]): string {
  const running = all.filter((s) => s.status === 'running');
  const steps = all.filter((s) => s.status !== 'running');
  const count = (k: StepKind) => steps.filter((s) => s.kind === k).length;
  const parts: string[] = [];
  const reads = count('read');
  const searches = count('search');
  const thoughts = count('think');
  const edits = count('edit');
  if (steps.length === 1) parts.push(quietStep(steps[0]!));
  else {
    if (edits) parts.push(`edited ${edits} ${edits === 1 ? 'file' : 'files'}`);
    if (reads) parts.push(`read ${reads} ${reads === 1 ? 'file' : 'files'}`);
    if (searches) parts.push(`searched ${searches} ${searches === 1 ? 'time' : 'times'}`);
    if (thoughts) parts.push(`thought ${thoughts === 1 ? 'once' : `${thoughts} times`}`);
  }
  if (running.length === 1) parts.push(quietStep(running[0]!));
  else if (running.length > 1) parts.push(`${running.length} more running`);
  return parts
    .map((part, i) => {
      const first = part.charAt(0);
      return (i === 0 ? first.toUpperCase() : first.toLowerCase()) + part.slice(1);
    })
    .join(', ');
}

// ── People ───────────────────────────────────────────────────────────────────

export interface Participant {
  /** One per identity; two participants may share a name. */
  id: string;
  name: string;
  kind: 'person' | 'agent' | 'trigger';
  /** How they took part, one fact each: "Started the run from Slack", "2 messages". */
  details: string[];
  /** An outside account with no name to show, drawn with a neutral mark. */
  unnamed?: true;
  /** The provider of an outside account no person is linked to: "GitHub". */
  outside?: string;
}

/**
 * Everyone involved, from the run's messages, one entry per identity: a platform principal by its
 * id, the sender of the delivery that started the run by its matched user or its outside account,
 * a person an event names by that name, and a trigger with no person behind it.
 */
export function participantsOf(run: RunView): Participant[] {
  const by = new Map<
    string,
    {
      name: string;
      kind: Participant['kind'];
      messages: number;
      started: boolean;
      via?: string;
      unnamed?: true;
      outside?: string;
    }
  >();
  let first = true;
  let starter: Extract<Entry, { type: 'message' }>['author']['sender'];
  for (const e of run.entries) {
    if (e.type !== 'message') continue;
    // A sender the run never recorded is nobody the rail can name.
    if (e.author.unrecorded) {
      first = false;
      continue;
    }
    const actor = e.event?.actor;
    const sender = e.author.sender;
    const person = e.author.kind === 'person' || actor?.kind === 'person' || sender !== undefined;
    const kind: Participant['kind'] = person
      ? 'person'
      : e.author.kind === 'agent'
        ? 'agent'
        : 'trigger';
    if (sender) starter = sender;
    const outside =
      e.author.kind === 'trigger' && actor?.kind === 'person' ? actor.name : undefined;
    // An event is the starter's only when it carries the starter's outside id. A name is never
    // an id: a GitHub login can read like another account's numeric id.
    const account = outside !== undefined ? actor?.external_id : undefined;
    const again = account !== undefined && account === starter?.externalId ? starter : undefined;
    const id =
      (sender ?? again)?.key ??
      (outside !== undefined
        ? actor?.external_id
          ? `ext:${actor.external_id}`
          : `actor:${outside}`
        : e.author.kind === 'trigger'
          ? `trigger:${e.author.name}`
          : e.author.id
            ? `id:${e.author.id}`
            : `name:${e.author.name}`);
    const prev = by.get(id);
    const providerName = (e.author.provider && PROVIDER_NAME[e.author.provider]) || undefined;
    // How they reached the run: by hand, or through a provider's trigger.
    const via =
      e.author.kind !== 'trigger'
        ? undefined
        : e.author.via === 'manual'
          ? 'by hand'
          : providerName
            ? `from ${providerName}`
            : `through ${e.author.name}`;
    // An outside account no person is linked to is not counted as a person.
    const known = sender ?? again;
    const unmatched = known ? known.match === 'none' : outside !== undefined;
    const provider = unmatched ? (providerName ?? 'outside') : undefined;
    // A name that is the outside id is no name: Slack names its person by that id.
    const idOnly =
      outside !== undefined &&
      (actor?.external_id ? outside === actor.external_id : e.author.provider === 'slack');
    const outsideName = idOnly ? `${providerName ?? 'Outside'} account` : outside;
    by.set(id, {
      ...((prev?.outside ?? provider) ? { outside: prev?.outside ?? provider } : {}),
      name: prev?.name ?? sender?.name ?? outsideName ?? e.author.name,
      kind: prev?.kind ?? kind,
      messages: (prev?.messages ?? 0) + 1,
      started: prev?.started ?? first,
      via: prev?.via ?? via,
      ...(prev?.unnamed || sender?.unnamed || (!prev && !sender && idOnly)
        ? { unnamed: true }
        : {}),
    });
    first = false;
  }
  return [...by].map(([id, p]) => {
    const count = `${p.messages} ${p.messages === 1 ? 'message' : 'messages'}`;
    const details = p.started
      ? [p.via ? `Started the run ${p.via}` : 'Started the run', p.messages > 1 ? count : '']
      : [p.via === 'by hand' ? `${count}, sent by hand` : p.via ? `${count} ${p.via}` : count];
    return {
      id,
      name: p.name,
      kind: p.kind,
      details: details.filter(Boolean),
      ...(p.unnamed ? { unnamed: true } : {}),
      ...(p.outside ? { outside: p.outside } : {}),
    };
  });
}

/** A command without the plumbing: a leading `cd` dropped and a chain split into its commands. */
export function commandParts(step: Step): string[] {
  if (step.kind !== 'execute') return [step.target];
  const parts = step.target
    .split(/;\s*|&&\s*/)
    .map((p) => p.trim())
    .filter((p) => p && !/^cd\s+\S+$/.test(p));
  return parts.length ? parts : [step.target];
}

/** Elapsed time at `now` (ms): to the end for an ended run, to now for a live one. */
export function elapsedMs(run: RunView, now: number): number {
  const start = run.startedAt ? new Date(run.startedAt).getTime() : NaN;
  const end = run.endedAt ? new Date(run.endedAt).getTime() : now;
  return Number.isNaN(start) ? 0 : Math.max(0, end - start);
}

/** "1.2K", or the number itself under a thousand. */
export const compact = (n: number) => (n >= 1000 ? `${(n / 1000).toFixed(1)}K` : String(n));

/** The run's token use, as the rail and the end line both show it. */
export function tokensLine(run: RunView): string {
  const r = run.record;
  if (!r) return '';
  return `${compact(r.inputTokens)} in, ${compact(r.outputTokens)} out, ${compact(r.cachedTokens)} cached`;
}

export const ENDED: ReadonlySet<RunState> = new Set([
  'completed',
  'failed',
  'budget_exhausted',
  'terminated',
]);

/** "4m 05s", "18s", "820ms"; from two days on "3d 4h". */
export function formatSpan(ms: number): string {
  if (ms < 1000) return `${Math.round(ms)}ms`;
  const s = Math.round(ms / 1000);
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m ${String(s % 60).padStart(2, '0')}s`;
  const hours = Math.floor(m / 60);
  if (hours >= 48) return `${Math.floor(hours / 24)}d ${hours % 24}h`;
  return `${Math.floor(m / 60)}h ${String(m % 60).padStart(2, '0')}m`;
}

/** A local wall-clock time as "09:14". */
export function clockOf(iso: string): string {
  const t = new Date(iso);
  return Number.isNaN(t.getTime()) ? '' : t.toTimeString().slice(0, 5);
}
