/**
 * Builds the run page's view from what the run hook holds: the run record, its agent and the
 * transcript the event stream replayed. Tool calls arrive with each harness's own tool name and
 * input, and are read into ACP's shape here so every harness renders the same way.
 */
import type { IconName } from '@keelgate/hades';
import { PROVIDER_ICON, PROVIDER_NAME } from '@keelgate/components';
import type {
  RunBudgetStop,
  RunEventSummary,
  RunSender,
  RunSkills,
  RunSource,
  RunWithAttribution,
} from '@keelgate/shared/api';
import { fmtDateTime, localTimeZone } from '@keelgate/utils';
import { relativeTime } from '@keelgate/lib/relative-time';
import { isSafeUrl } from '@keelgate/lib/safe-url';
import type { AgentElement, HumanTurn, RunChatState, ToolCall } from '../_types';
import type { UseRunReturn } from '../_hooks/use-run';
import { describeTool, policyDenial, type ToolKind } from './tool-activity';
import {
  commandParts,
  ENDED,
  WORKING,
  stepOf,
  str,
  type AcpKind,
  type AcpToolCall,
  type Entry,
  type Plan,
  type QueuedMessage,
  type RunBundleView,
  type RunPluginView,
  type RunSkillView,
  type RunView,
  type TriggerEventSummary,
  type TriggerOrigin,
} from './run-view';

const ACP_KIND: Record<ToolKind, AcpKind> = {
  command: 'execute',
  read: 'read',
  write: 'edit',
  search: 'search',
  web: 'fetch',
  agent: 'other',
  mcp: 'other',
  platform: 'other',
  other: 'other',
};

/** The text of each file an edit call changed, from Claude Code's and Evo's inputs. */
function diffsOf(name: string, input: Record<string, unknown>): AcpToolCall['diffs'] {
  const path = str(input.file_path) ?? str(input.notebook_path) ?? str(input.path);
  if (!path) return undefined;
  if (name === 'Write' || name === 'write')
    return [{ path, oldText: null, newText: String(input.content ?? '') }];
  if (Array.isArray(input.edits))
    return input.edits.map((e: Record<string, unknown>) => ({
      path,
      oldText: String(e.old_string ?? e.oldText ?? ''),
      newText: String(e.new_string ?? e.newText ?? ''),
    }));
  const oldText = input.old_string;
  const newText = input.new_string;
  return typeof oldText === 'string' && typeof newText === 'string'
    ? [{ path, oldText, newText }]
    : undefined;
}

/** A Codex fileChange's paths and kinds; its text is not recorded. */
function changesOf(input: Record<string, unknown>): AcpToolCall['changes'] {
  if (!Array.isArray(input.changes)) return undefined;
  return input.changes.flatMap((c: { path?: unknown; kind?: unknown }) => {
    const path = str(c?.path);
    const kind = str(c?.kind) ?? str((c?.kind as { type?: unknown } | undefined)?.type);
    if (!path) return [];
    return [{ path, kind: kind === 'add' || kind === 'delete' ? kind : 'update' }];
  });
}

/** The code a command ended with, from the line Claude Code puts before its output or Evo after it. */
function exitCodeOf(result: string): number | undefined {
  const m = /Exit code (\d+)/.exec(result) ?? /Command exited with code (\d+)\s*$/.exec(result);
  return m ? Number(m[1]) : undefined;
}

/** A call recorded under the harness's own tool name, read into ACP's shape. */
export function acpCallOf(tool: ToolCall): AcpToolCall {
  const d = describeTool(tool.name, tool.input);
  const kind: AcpKind = d.kind === 'web' && !str(tool.input.url) ? 'search' : ACP_KIND[d.kind];
  const exit = d.kind === 'command' ? exitCodeOf(tool.result) : undefined;
  const denial = policyDenial(tool);
  return {
    id: tool.id,
    kind,
    title: d.target ? `${d.label} ${d.target}` : d.label,
    status:
      tool.status === 'running' ? 'in_progress' : tool.status === 'error' ? 'failed' : 'completed',
    rawInput: tool.input,
    ...(tool.result ? { output: tool.result } : {}),
    ...(exit !== undefined ? { exitCode: exit } : {}),
    ...(d.kind === 'write' ? { diffs: diffsOf(tool.name, tool.input) } : {}),
    ...(tool.name === 'fileChange' ? { changes: changesOf(tool.input) } : {}),
    meta: { toolName: tool.name, ...(tool.parentId ? { parentId: tool.parentId } : {}) },
    startedAt: tool.startedAt ?? tool.receivedAt,
    endedAt: tool.endedAt,
    // The browser's clock counts a call it saw start: the server's may be off.
    ...(tool.status === 'running' && {
      since: tool.live ? tool.receivedAt : (tool.startedAt ?? tool.receivedAt),
    }),
    ...(tool.truncated ? { truncated: { originalBytes: tool.originalBytes } } : {}),
    ...(denial
      ? {
          policy: {
            allowed: false,
            scope: '',
            reason: denial.blocked ? `Blocked ${denial.blocked}` : 'Blocked by policy',
          },
        }
      : {}),
  };
}

const PLAN_TOOLS = new Set(['TodoWrite', 'update_todos']);
const PLAN_STATUS: Record<string, Plan['items'][number]['status']> = {
  completed: 'done',
  in_progress: 'active',
};

/** The agent's to-do list, from Claude Code's or Evo's call. */
function planOf(tool: ToolCall): Plan {
  const todos = Array.isArray(tool.input.todos) ? tool.input.todos : [];
  return {
    items: todos.map((t: { content?: unknown; status?: unknown }) => ({
      text: String(t?.content ?? ''),
      status: PLAN_STATUS[String(t?.status)] ?? 'pending',
    })),
  };
}

const VIA_ICON: Record<string, IconName> = {
  manual: 'play',
  scheduled: 'clock',
  event: 'activity',
  webhook: 'webhook',
};

/** A recorded event summary, drawn with the icon of the system it came from. */
export function eventSummaryOf(e: RunEventSummary, origin: TriggerOrigin): TriggerEventSummary {
  const icon =
    (origin.provider && PROVIDER_ICON[origin.provider]) ||
    (origin.via && VIA_ICON[origin.via]) ||
    'zap';
  const p = e.preview;
  // A preview that only repeats the object's name, with nothing else to say, is not drawn.
  const informative =
    p &&
    (p.facts?.length ||
      p.status ||
      p.added !== undefined ||
      p.removed !== undefined ||
      p.title !== e.object.label);
  return {
    actor: { ...e.actor, ...(e.actor.kind === 'person' ? {} : { icon }) },
    verb: e.verb,
    object: e.object,
    ...(e.quote ? { quote: e.quote } : {}),
    ...(p && informative
      ? {
          unfurl: {
            icon,
            title: p.title,
            meta: p.facts ?? [],
            ...(p.added !== undefined || p.removed !== undefined
              ? { diff: { added: p.added ?? 0, removed: p.removed ?? 0 } }
              : {}),
            ...(p.status ? { status: p.status } : {}),
          },
        }
      : {}),
  };
}

/**
 * An event by the run's matched sender names the person first: "Dev (dana-lee)". An event
 * with no outside id is the sender's only when it started the run.
 */
function withMatchedPerson(
  event: TriggerEventSummary,
  sender: RunSender | undefined,
  starting: boolean,
): TriggerEventSummary {
  const actor = event.actor;
  if (!sender?.user_name || sender.match === 'none' || actor.kind !== 'person') return event;
  const same = actor.external_id ? actor.external_id === sender.external_id : starting;
  if (!same) return event;
  const name = sender.name ? `${sender.user_name} (${sender.name})` : sender.user_name;
  return { ...event, actor: { ...actor, name } };
}

/** The provider of the delivery that started the run, from its trigger link. */
function triggerProvider(sources: RunSource[]): RunSource['provider'] {
  return sources.find((s) => s.kind === 'trigger')?.provider;
}

/** The provider a sender records, when it is one the console names. Older records have none. */
function senderProvider(sender: RunSender | undefined): RunSource['provider'] {
  const provider = sender?.provider;
  return provider && Object.hasOwn(PROVIDER_NAME, provider)
    ? (provider as keyof typeof PROVIDER_NAME)
    : undefined;
}

/**
 * A message to the run. A trigger_message is a trigger joining the run; the first message of a
 * trigger-started run is the trigger's own; any other is a person's, named by its sender.
 */
function messageEntry(
  t: HumanTurn,
  first: boolean,
  run: RunWithAttribution | null,
): Extract<Entry, { type: 'message' }> {
  const time = t.timestamp.slice(0, 5);
  const started = run?.started_by;
  if (t.fromTrigger || (first && started && !t.sender)) {
    // The run records the sender of the delivery that started it; a joined message carries its own.
    const s = t.fromTrigger ? t.triggerSender : started?.sender;
    // A message's own sender names its provider: a Slack message can join a run GitHub started.
    const provider = senderProvider(s) ?? triggerProvider(run?.sources ?? []);
    const origin: TriggerOrigin = {
      via: t.fromTrigger ? undefined : started?.trigger_kind,
      provider,
    };
    const name = t.fromTrigger ?? started?.trigger_name ?? 'Trigger';
    const named = s?.user_name ?? s?.name;
    // The outside id is not a name. A Slack event names its person by that id, so the event is no source either.
    const sender = s && {
      name: named ?? (provider ? `${PROVIDER_NAME[provider]} account` : 'Outside account'),
      ...(named ? {} : { unnamed: true as const }),
      match: s.match,
      key: s.match !== 'none' && s.user_id ? `id:${s.user_id}` : `ext:${s.external_id}`,
      externalId: s.external_id,
    };
    return {
      type: 'message',
      id: t.id,
      time,
      author: { kind: 'trigger', name, ...origin, ...(sender ? { sender } : {}) },
      text: t.content,
      ...(t.fromTrigger ? { joined: true } : {}),
      ...(t.event
        ? {
            // A joined message from before its sender was recorded may still be the starter's account.
            event: withMatchedPerson(
              eventSummaryOf(t.event, origin),
              s ?? started?.sender,
              !t.fromTrigger,
            ),
          }
        : {}),
    };
  }
  const name = t.sender?.name || (first && run?.created_by_name) || '';
  const principal = t.sender?.id ?? (first ? run?.created_by : undefined);
  return {
    type: 'message',
    id: t.id,
    time,
    author: name
      ? {
          kind: t.sender?.type === 'AGENT' ? 'agent' : 'person',
          name,
          ...(principal ? { id: principal } : {}),
        }
      : { kind: 'person', name: '', unrecorded: true },
    text: t.content,
    ...(t.mentions?.length ? { mentions: t.mentions } : {}),
    ...(t.delivery === 'failed' ? { error: t.error ?? 'The message was not sent.' } : {}),
  };
}

/**
 * The entries of elements that no longer change. An element is replaced, never changed, so its entry
 * can stay the same object, which lets the thread skip every row but the one being written.
 */
const settled = new WeakMap<AgentElement, Entry>();

/** `open`: the agent is still at it, so more may come. */
function elementEntry(el: AgentElement, id: string, open: boolean): Entry {
  const known = open ? undefined : settled.get(el);
  if (known && (known.id === id || el.kind === 'tool')) return known;
  const entry = newEntry(el, id, open);
  if (!open) settled.set(el, entry);
  return entry;
}

function newEntry(el: AgentElement, id: string, open: boolean): Entry {
  switch (el.kind) {
    case 'text':
      return { type: 'text', id, text: el.content, ...(open && { streaming: true }) };
    case 'thinking':
      return {
        type: 'call',
        id,
        call: {
          id,
          kind: 'think',
          title: '',
          status: open ? 'in_progress' : 'completed',
          output: el.content,
          startedAt: el.startedAt,
          endedAt: open ? undefined : el.endedAt,
          ...(open && { since: el.since }),
        },
      };
    case 'tool':
      return PLAN_TOOLS.has(el.tool.name)
        ? { type: 'plan', id, plan: planOf(el.tool) }
        : { type: 'call', id: el.tool.id, call: acpCallOf(el.tool) };
    case 'stopped':
      return {
        type: 'notice',
        id,
        text: el.byGuardrail ? 'Paused by the loop guard' : 'Stopped',
      };
    case 'notice':
      return {
        type: 'notice',
        id,
        text: el.message,
        ...(el.tone ? { tone: el.tone } : {}),
        ...(el.output ? { output: el.output } : {}),
      };
  }
}

const messages = new WeakMap<
  HumanTurn,
  { first: boolean; run: RunWithAttribution | null; entry: Entry }
>();

/** A message's entry, the same object until the run is read again. */
function knownMessageEntry(t: HumanTurn, first: boolean, run: RunWithAttribution | null): Entry {
  const known = messages.get(t);
  if (known && known.first === first && known.run === run) return known.entry;
  const entry = messageEntry(t, first, run);
  messages.set(t, { first, run, entry });
  return entry;
}

/** The thread in order, and the messages still waiting for the agent's next step. */
export function entriesOf(
  turns: RunChatState['turns'],
  run: RunWithAttribution | null,
  streaming: boolean,
): { entries: Entry[]; queued: QueuedMessage[] } {
  const entries: Entry[] = [];
  const queued: QueuedMessage[] = [];
  const firstHuman = turns.find((t) => t.type === 'human');
  turns.forEach((t, ti) => {
    if (t.type === 'human') {
      if (t.delivery === 'queued') queued.push({ id: t.id, text: t.content });
      else entries.push(knownMessageEntry(t, t === firstHuman, run));
      return;
    }
    if (t.type === 'error') {
      entries.push({
        type: 'notice',
        id: t.id,
        text: t.message,
        tone: 'error',
        ...(t.detail ? { detail: t.detail } : {}),
      });
      return;
    }
    const live = streaming && ti === turns.length - 1;
    t.elements.forEach((el, i) => {
      entries.push(elementEntry(el, `${t.id}-${i}`, live && i === t.elements.length - 1));
    });
  });
  return { entries, queued };
}

/** What the agent is doing now, in a few words. */
function activityOf(a: UseRunReturn['liveActivity']): string | undefined {
  switch (a?.kind) {
    case 'retry':
      return `Retrying the model call (${a.attempt} of ${a.maxRetries})${
        a.error ? `: ${a.error.split('\n')[0]}` : ''
      }`;
    case 'waking':
      return 'Waking the agent';
    case 'sandbox':
      return a.waiting ? `The sandbox is ${a.waiting}` : 'Starting the sandbox';
    case 'tool': {
      const s = stepOf(acpCallOf(a.tool));
      return `${s.verb} ${commandParts(s)[0]}`.trim();
    }
    case 'writing':
      return 'Writing';
    case 'thinking':
      return 'Thinking';
    default:
      return undefined;
  }
}

/** Whose budget stopped the run, by name or by its level; the ceiling's id is never shown. */
function budgetWhose(b: RunBudgetStop): string {
  if (b.owner_name) return `${b.owner_name}'s ${b.window} budget`;
  if (b.scope === 'run' || b.scope === 'delegator_run') return "this run's budget";
  return b.scope === 'tenant' ? "the tenant's budget" : "the agent's budget";
}

/** A title from a message is cut to this many characters, about one line of the header. */
const TITLE_MAX = 60;

/** The first line of a person's first message, which titles their run until its summary arrives. */
function firstLineOf(turns: RunChatState['turns'], run: RunWithAttribution | null): string {
  if (!run || run.started_by) return '';
  const first = turns.find((t) => t.type === 'human');
  if (first?.type !== 'human' || first.fromTrigger) return '';
  const line =
    first.content
      .split('\n')
      .find((l) => l.trim())
      ?.trim() ?? '';
  if (line.length <= TITLE_MAX) return line;
  // One character past the limit shows whether the last word ends there or runs on. A long token
  // such as a URL would leave little of the line, so it is cut mid-token instead.
  const atWord = line.slice(0, TITLE_MAX + 1).replace(/\s+\S*$/, '');
  return `${atWord.length >= TITLE_MAX / 2 ? atWord.slice(0, TITLE_MAX) : line.slice(0, TITLE_MAX)}…`;
}

function skillView(
  ref: { marketplace: string; path: string },
  s: RunSkills['skills'][number] | undefined,
): RunSkillView {
  return {
    name: s?.name || ref.path.split('/').pop()!,
    marketplace: ref.marketplace,
    path: ref.path,
    commit: s && !s.error && s.commit ? s.commit : null,
    ...(s?.commit && !s.error ? { invocations: s.invocations ?? null } : {}),
    ...(s?.error ? { reason: s.error } : {}),
  };
}

/**
 * The run's bundles with each skill's commit, or null for a skill that was not delivered. A plugin's
 * skills are shown with the plugin, so a bundle left with none is left out.
 */
export function runBundles(skills: RunSkills | undefined): RunBundleView[] {
  if (!skills) return [];
  const byKey = new Map(skills.skills.map((s) => [`${s.marketplace}:${s.path}`, s]));
  return skills.bundles.flatMap((b) => {
    const own = b.skills.filter((ref) => !byKey.get(`${ref.marketplace}:${ref.path}`)?.plugin);
    if (own.length === 0 && skills.plugins?.some((p) => p.bundles.includes(b.slug))) return [];
    return [
      {
        name: b.name || b.slug,
        slug: b.slug,
        skills: own.map((ref) => skillView(ref, byKey.get(`${ref.marketplace}:${ref.path}`))),
      },
    ];
  });
}

/** The run's plugins, each with the skills it brought. */
export function runPlugins(skills: RunSkills | undefined): RunPluginView[] {
  return (skills?.plugins ?? []).map((plugin) => ({
    plugin,
    skills: (skills?.skills ?? [])
      .filter(
        (s) => s.plugin === plugin.name && (s.pluginSource ?? plugin.source) === plugin.source,
      )
      .map((s) => skillView(s, s)),
  }));
}

/**
 * The run page's view of the run. A live run's elapsed time is left at zero; the page sets it
 * from the clock, so a tick does not rebuild the transcript.
 */
export function toRunView(s: UseRunReturn): RunView {
  const { run, agentType } = s;
  const state = s.runState ?? run?.state;
  const startedAt = run?.started_at ?? run?.created_at ?? '';
  const endedAt =
    state !== undefined && ENDED.has(state) ? (run?.completed_at ?? undefined) : undefined;
  const limit = agentType?.budget?.per_run_limit_usd;
  const b = s.budgetStop;
  const u = run?.usage;
  const { entries, queued } = entriesOf(s.turns, run, s.isStreaming);
  const agentName = agentType?.name ?? run?.agent_name ?? 'Agent';
  const view: RunView = {
    id: s.runId,
    summary: run?.summary || firstLineOf(s.turns, run) || `${agentName} run`,
    agent: { name: agentName, slug: s.slug },
    // An agent with no framework recorded runs on Claude Code, the session manager's default.
    harness: agentType ? agentType.framework || 'claude-code' : '',
    model: run?.model_id || agentType?.model_id || '',
    ...(run?.model_chosen ? { modelChosen: true } : {}),
    ...(run?.reasoning_effort ? { effort: run.reasoning_effort } : {}),
    ...(state ? { state } : {}),
    startedAt,
    ...(endedAt ? { endedAt } : {}),
    durationMs: 0,
    sources: run?.sources ?? [],
    ...(agentType?.identity_mode === 'delegated'
      ? { actingFor: run?.created_by_name ?? run?.created_by ?? 'its starter' }
      : {}),
    spend: { usd: s.spentUsd, limitUsd: typeof limit === 'number' && limit > 0 ? limit : null },
    traceUrl: isSafeUrl(s.traceUrl) ? s.traceUrl : null,
    entries,
    queued,
    activity: activityOf(s.liveActivity),
    ...(run
      ? {
          record: {
            requests: u?.request_count ?? 0,
            inputTokens: u?.input_tokens ?? 0,
            outputTokens: u?.output_tokens ?? 0,
            cacheReadTokens: u?.cache_read_tokens ?? 0,
            cachedTokens: (u?.cache_read_tokens ?? 0) + (u?.cache_creation_tokens ?? 0),
            ...(s.sandbox
              ? { sandbox: { image: s.sandbox.image, environment: s.sandbox.environment } }
              : {}),
            connectors: (agentType?.connectors ?? []).map((c) => ({
              connection: c.connection,
              actions: c.actions,
            })),
            bundles: runBundles(run.skills),
            plugins: runPlugins(run.skills),
            skillsUnavailable: run.skills?.error === 'skills_unavailable',
          },
        }
      : {}),
    ...(run?.record_deleted_at
      ? { recordDeleted: { at: run.record_deleted_at, keptDays: run.record_kept_days ?? 0 } }
      : {}),
    ...(b
      ? {
          budgetStop: {
            whose: budgetWhose(b),
            limitUsd: b.limit_usd,
            resets: b.resets_at ? fmtDateTime(b.resets_at, localTimeZone()) : '',
          },
        }
      : {}),
  };
  return view;
}

/** One of the agent's earlier runs, for the sessions pane. */
export interface EarlierRun {
  id: string;
  label: string;
  /** How long ago it started: "3h". */
  meta: string;
  running: boolean;
  /** For a reply or its place in the queue. */
  waiting: boolean;
  /** The run ended in failure or at its budget. */
  failed: boolean;
}

export function earlierRunsOf(runs: RunWithAttribution[]): EarlierRun[] {
  return runs.map((r) => ({
    id: r.id,
    label: r.summary || `Run ${r.id.slice(0, 8)}`,
    meta: relativeTime(r.created_at).replace(/ ago$/, ''),
    running: WORKING.has(r.state),
    waiting: r.state === 'pending' || r.state === 'idle',
    failed: r.state === 'failed' || r.state === 'budget_exhausted',
  }));
}
