'use client';

import { useState, useEffect, useRef, useCallback, useMemo } from 'react';
import { useBrand } from '@keelgate/theme/brand-provider';
import { useSession } from '@keelgate/app/(dashboard)/_components/permissions-provider';
import type {
  RunChatState,
  Turn,
  AgentTurn,
  AgentElement,
  RunState,
  ToolCall,
  LiveActivity,
} from '../_types';
import { settlePieces } from '../_lib/settle-pieces';
import { ENDED } from '../_lib/run-view';
import { loadErrorMessage } from '@keelgate/lib/load-error';
import { ApiRoute } from '@keelgate/lib/routing';
import type {
  AgentType,
  HumanMessagePayload,
  RunBudgetStop,
  RunStatePayload,
  RunWithAttribution,
  RunsPageResponse,
  SandboxSetupPayload,
  SandboxEnvironmentPayload,
  TriggerMessagePayload,
} from '@keelgate/shared/api';
import { setupLine } from '@keelgate/lib/sandbox-setup';
import { localTimeZone } from '@keelgate/utils';
import type { MentionFieldValue } from '@keelgate/hades';
import { markTag, mentionsOf, refusalOf, refusalText } from '../../../../../_lib/tags';

// ── In-progress turn accumulator ─────────────────────────────────────────────

interface InProgress {
  turn: AgentTurn;
  // true once the turn's time comes from a recorded event. Streamed deltas are
  // not replayed, so a turn is stamped by its first recorded event on reload;
  // live turns take the same time once that event arrives.
  stamped: boolean;
}

/** Streamed text that its recorded text has not replaced yet, and where it is drawn. */
interface Piece {
  turnId: string;
  /** The place among the turn's elements. */
  index: number;
  content: string;
}

interface Unsettled {
  text: Piece[];
  thinking: Piece[];
  /** The first text piece after the latest human message the platform recorded. */
  textFrom: number;
}

const NOTHING_UNSETTLED: Unsettled = { text: [], thinking: [], textFrom: 0 };

// Events recorded in run_events: the ones a reload replays.
const RECORDED = new Set([
  'text_block',
  'tool_use',
  'tool_result',
  'message_complete',
  'turn_stopped',
  'run_error',
  'api_retry',
  'sandbox_status',
  'sandbox_environment',
  'sandbox_setup',
  'agent_waking',
]);

// ── Event payload shapes ──────────────────────────────────────────────────────

interface TextDeltaPayload {
  delta: string;
}
interface ThinkingDeltaPayload {
  delta: string;
}
interface ToolUsePayload {
  id: string;
  name: string;
  input?: Record<string, unknown>;
  parent_tool_use_id?: string;
}
interface ToolResultPayload {
  tool_use_id: string;
  parent_tool_use_id?: string;
  content?: unknown;
  is_error?: boolean;
  truncated?: boolean;
  original_bytes?: number;
}
interface MessageCompletePayload {
  text: string;
  thinking?: string;
  interrupted?: boolean;
}
interface RunErrorPayload {
  code: string;
  message: string;
  /** Set on the lost sandbox that failed the run. */
  ended?: boolean;
}
interface ApiRetryPayload {
  attempt: number;
  max_retries: number;
  error?: string;
}
interface SandboxStatusPayload {
  phase: string;
  elapsed_ms: number;
  /** On a provisioning phase, what the sandbox waits for. */
  message?: string;
}
interface GuardrailWarningPayload {
  kind: string;
  count: number;
  tool: string;
}

// ── Hook return type ──────────────────────────────────────────────────────────

/**
 * Live status of the SSE connection to the run's event stream.
 *
 * - 'connecting'   — initial state and during EventSource auto-reconnect attempts.
 * - 'open'         — connection established; events flowing.
 * - 'reconnecting' — connection dropped at least once; browser is retrying.
 * - 'closed'       — terminal failure (auth rejected, run not found, network down
 *                    long enough that the browser gave up). User intervention needed.
 */
export type ConnectionStatus = 'connecting' | 'open' | 'reconnecting' | 'closed';

export interface UseRunReturn extends RunChatState {
  /** True while the current agent turn of a run that has not ended is still streaming. */
  isStreaming: boolean;
  /** True after a human message is sent and before the first agent event arrives. */
  isPending: boolean;
  /** True when runState is starting or active — covers initial navigation and mid-turn reconnects. */
  isBusy: boolean;
  /** True while the run is pending or starting. It takes no messages until it is active. */
  isStarting: boolean;
  /** SSE connection lifecycle status — surfaced in the UI as a banner when not 'open'. */
  connectionStatus: ConnectionStatus;
  /** What the agent is doing while nothing visible streams; null when not busy. */
  liveActivity: LiveActivity | null;
  /** `draft` holds the tags of the text, so a refused message can come back with them. */
  addHumanMessage: (content: string, draft?: MentionFieldValue) => void;
  /** A message the API refused, to put back in the composer. */
  returned: ReturnedMessage | null;
  /** True once the run refused a message because it had ended. The message is in `returned`. */
  refusedAsEnded: boolean;
  /** The HTTP status behind `loadError`; null when the server could not be reached. */
  loadStatus: number | null;
  /** Reads the run again after a failed first read. */
  retryLoad: () => void;
  interruptRun: () => void;
  /** Ends the run at once, which frees its sandbox. */
  endRun: () => void;
  /** The server has not answered endRun yet. */
  isEnding: boolean;
  /** Manually re-open the SSE stream after a terminal failure. */
  reconnect: () => void;
}

export interface ReturnedMessage {
  draft: MentionFieldValue;
  /** Why, or null when the composer says it by other means. */
  error: string | null;
}

/** The answers that refuse a tag of a message, not the run or the connection. */
const TAG_REFUSED = new Set([400, 403, 404, 503]);

/** How long after it opened a stream may still be replaying. */
const REPLAY_MS = 2000;

const SANDBOX_STARTING = new Set(['provisioning', 'container_ready']);

// ── useRun ────────────────────────────────────────────────────────────────────

export function useRun(runId: string, slug: string): UseRunReturn {
  const { productName } = useBrand();
  // The signed-in person, recorded as the sender of a message sent from this page until its echo.
  const { user } = useSession();
  // The stream's handlers read the viewer through a ref, so the session loading does not reopen it.
  const userRef = useRef(user);
  useEffect(() => {
    userRef.current = user;
  }, [user]);
  // Null until the API or the stream reports the run's state.
  const [runState, setRunState] = useState<RunState | null>(null);
  const [run, setRun] = useState<RunWithAttribution | null>(null);
  const [agentType, setAgentType] = useState<AgentType | null>(null);
  const [earlierRuns, setEarlierRuns] = useState<RunWithAttribution[]>([]);
  const [earlierRunsError, setEarlierRunsError] = useState<string | null>(null);
  const [budgetStop, setBudgetStop] = useState<RunBudgetStop | null>(null);
  const [sandbox, setSandbox] = useState<SandboxEnvironmentPayload | null>(null);
  const [traceUrl, setTraceUrl] = useState<string | null>(null);
  const [canSteer, setCanSteer] = useState<boolean | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [loadStatus, setLoadStatus] = useState<number | null>(null);
  // Bumped to read everything about the run again after a failed first read.
  const [loadKey, setLoadKey] = useState(0);
  const [stopError, setStopError] = useState<string | null>(null);
  const [isEnding, setIsEnding] = useState(false);
  const [committedTurns, setCommittedTurns] = useState<Turn[]>([]);
  const [inProgressTurn, setInProgressTurn] = useState<AgentTurn | null>(null);
  const [isPending, setIsPending] = useState(false);
  const [refusedAsEnded, setRefusedAsEnded] = useState(false);
  const [returned, setReturned] = useState<ReturnedMessage | null>(null);
  // Live run spend; refreshes as turns complete.
  const [spentUsd, setSpentUsd] = useState(0);
  const [connectionStatus, setConnectionStatus] = useState<ConnectionStatus>('connecting');
  // Bumped to force the SSE effect to re-run on manual reconnect.
  const [reconnectKey, setReconnectKey] = useState(0);
  // Activity strip inputs: a sandbox being started and a provider retry.
  const [sandboxStarting, setSandboxStarting] = useState(false);
  const [sandboxWaiting, setSandboxWaiting] = useState<string>();
  // Set by agent_waking: the run's start bound a container to its cold agent.
  const [agentWaking, setAgentWaking] = useState(false);
  const [retry, setRetry] = useState<{
    attempt: number;
    maxRetries: number;
    error: string;
  } | null>(null);

  const inProgressRef = useRef<InProgress | null>(null);
  // RAF handle for batching text_delta / thinking_delta state flushes to ~60fps.
  const rafHandleRef = useRef<number | null>(null);
  // Tracks optimistically-added human messages so the echoed SSE event is skipped.
  const pendingHumanMessages = useRef<string[]>([]);
  // Messages sent mid-turn, by turn id, and whether a tool boundary or turn end
  // has passed since: the agent reads a queued message at the next boundary, so
  // its next output after one means the message was delivered.
  const queuedRef = useRef<Map<string, boolean>>(new Map());
  const runStateRef = useRef<RunState | null>(null);
  const humanSeq = useRef(0);
  // Monotonic ids for turns: replayed events arrive within one millisecond.
  const turnSeq = useRef(0);
  // Streamed pieces can be lost with a connection; the recorded text cannot. The pieces are kept
  // here until it arrives, across the turns that a message sent meanwhile splits them over.
  const unsettled = useRef<Unsettled>(NOTHING_UNSETTLED);
  // When the stream opened: what it sends at once is the replay of what happened before.
  const openedAt = useRef(Infinity);
  // Calls a mid-turn message moved into a committed part of their turn.
  const splitToolIds = useRef<Set<string>>(new Set());

  // Refresh the live run-usage meter from the gateway (spend + tokens). Stable
  // per runId so it can be called from both the mount effect and the SSE
  // event handlers without re-subscribing the stream.
  const loadUsage = useCallback(() => {
    if (!runId) return;
    void fetch(`/api/agents/runs/${runId}/usage`)
      .then((r) => (r.ok ? r.json() : null))
      .then((body: { spend_usd?: number } | null) => {
        if (typeof body?.spend_usd === 'number') setSpentUsd(body.spend_usd);
      })
      .catch(() => undefined);
  }, [runId]);

  // Reads the run and its agent. Called on mount, with each usage refresh and when the run
  // ends, so its sources, end time and token totals stay current.
  const loadedRef = useRef(false);
  // Reads overlap during a live run; only the latest one's answer is kept.
  const loadSeq = useRef(0);
  const loadRun = useCallback(() => {
    if (!runId) return;
    const seq = ++loadSeq.current;
    // A failed re-read keeps the page it already drew; only a failed first read replaces it.
    const fail = (message: string, status: number | null = null) => {
      if (loadedRef.current || seq !== loadSeq.current) return;
      setLoadError(message);
      setLoadStatus(status);
    };
    void fetch(ApiRoute.runs.detail(runId))
      .then(async (r) => {
        if (r.ok) return r.json();
        // A run the caller may not read answers 404, so its existence does not leak.
        fail(
          r.status === 404
            ? 'This run does not exist, or you do not have access to it.'
            : loadErrorMessage(r.status, 'this run'),
          r.status,
        );
        return {};
      })
      .then(
        (body: {
          can_steer?: boolean | null;
          trace_url?: string | null;
          data?: RunWithAttribution;
          agent_type?: AgentType | null;
        }) => {
          if (!body.data || seq !== loadSeq.current) return;
          loadedRef.current = true;
          setLoadError(null);
          setCanSteer(typeof body.can_steer === 'boolean' ? body.can_steer : null);
          setTraceUrl(body.trace_url ?? null);
          setRun(body.data);
          if (body.data.state && runStateRef.current === null) {
            runStateRef.current = body.data.state;
            setRunState(body.data.state);
          }
          if (body.agent_type) setAgentType(body.agent_type);
        },
      )
      .catch(() => fail('Could not load this run: the server could not be reached.'));
  }, [runId]);

  // Throttled wrapper around loadUsage for the high-frequency stream events. A
  // single agent turn spans many LLM calls (each tool cycle is its own gateway
  // request that writes a usage row), so spend climbs at every call boundary —
  // not just at turn end. The stream fires bursts of events (text deltas, a
  // cluster of tool_use blocks) so we coalesce: refresh at most once per
  // window, with a trailing call so the last burst is never dropped.
  const usageRefreshRef = useRef<{ last: number; timer: ReturnType<typeof setTimeout> | null }>({
    last: 0,
    timer: null,
  });
  const scheduleUsageRefresh = useCallback(() => {
    const MIN_INTERVAL_MS = 1500;
    const t = usageRefreshRef.current;
    const now = Date.now();
    const wait = t.last + MIN_INTERVAL_MS - now;
    const refresh = () => {
      t.last = Date.now();
      loadUsage();
      loadRun();
    };
    if (wait <= 0) refresh();
    else if (t.timer === null) {
      t.timer = setTimeout(() => {
        t.timer = null;
        refresh();
      }, wait);
    }
  }, [loadUsage, loadRun]);

  // Adds a human message to the transcript. A message sent mid-turn splits the
  // turn so the bubble sits after what the agent had already said, live and on
  // replay alike; the agent's later output starts a new turn below it.
  const appendHuman = useCallback((turn: Turn) => {
    const inProgress = inProgressRef.current;
    if (!inProgress) {
      setCommittedTurns((prev) => [...prev, turn]);
      return;
    }
    if (rafHandleRef.current !== null) {
      cancelAnimationFrame(rafHandleRef.current);
      rafHandleRef.current = null;
    }
    for (const el of inProgress.turn.elements) {
      if (el.kind === 'tool') splitToolIds.current.add(el.tool.id);
    }
    inProgressRef.current = null;
    setInProgressTurn(null);
    setCommittedTurns((prev) => [...prev, inProgress.turn, turn]);
  }, []);

  // Fetch the run, its opening usage snapshot and the agent's earlier runs.
  useEffect(() => {
    if (!runId) return;
    loadRun();
    loadUsage();
    if (!slug) return;
    const failed = 'Other runs could not be loaded.';
    void fetch(`${ApiRoute.runs.listForType(encodeURIComponent(slug))}?limit=8`)
      .then(async (r) => {
        if (!r.ok) {
          setEarlierRunsError(failed);
          return;
        }
        const body = (await r.json()) as RunsPageResponse;
        setEarlierRunsError(null);
        setEarlierRuns((body.data ?? []).filter((x) => x.id !== runId));
      })
      .catch(() => setEarlierRunsError(failed));
  }, [runId, slug, loadKey, loadRun, loadUsage]);

  // Subscribe to the SSE event stream for this run.
  useEffect(() => {
    if (!runId) return;

    // The initial state is 'connecting'; reconnect() resets it before bumping
    // reconnectKey, so we don't need to setConnectionStatus here.
    const es = new EventSource(`/api/agents/runs/${runId}/events`);
    // Capture the throttle state object for the cleanup below — the ref's
    // .current is mutated but never reassigned, so this stays the live object.
    const usageRefresh = usageRefreshRef.current;
    const queued = queuedRef.current;

    // EventSource auto-reconnects on transient drops using the Last-Event-ID
    // protocol. `onopen` fires both on first connect and on a successful
    // reconnect; `onerror` fires whenever the connection drops or fails to
    // open. Distinguish "trying to reconnect" from "terminally closed" by
    // inspecting es.readyState:
    //   - CONNECTING (0) → still trying; surface as 'reconnecting' after first open
    //   - CLOSED (2)     → browser gave up (4xx/5xx response on reconnect or
    //                       cors/network failure); user must manually retry.
    es.onopen = () => {
      openedAt.current = Date.now();
      setConnectionStatus('open');
    };
    es.onerror = () => {
      if (es.readyState === EventSource.CLOSED) {
        setConnectionStatus('closed');
        // Flush any in-progress turn so the chat doesn't appear stuck in
        // mid-response state when the stream is permanently lost.
        flushInProgress();
      } else {
        // CONNECTING: the browser is auto-retrying. Reflect that in the UI
        // so the user knows the stream is degraded, without nuking state.
        setConnectionStatus('reconnecting');
      }
    };

    // Cancel any pending RAF and synchronously flush ref state to React.
    // Call this before any structural change (tool events, completion, flush).
    function syncNow(): void {
      if (rafHandleRef.current !== null) {
        cancelAnimationFrame(rafHandleRef.current);
        rafHandleRef.current = null;
      }
      if (inProgressRef.current) {
        setInProgressTurn({ ...inProgressRef.current.turn });
      }
    }

    // Commits the in-progress turn. endRunning marks calls still running as
    // stopped: the turn ended (an error, the run settling) without their results.
    // The record of what such a turn streamed may still follow, so its pieces wait for it.
    function flushInProgress(endRunning = false): void {
      if (rafHandleRef.current !== null) {
        cancelAnimationFrame(rafHandleRef.current);
        rafHandleRef.current = null;
      }
      if (!endRunning) unsettled.current = NOTHING_UNSETTLED;
      if (endRunning) {
        // A turn split by a mid-turn message may hold calls in a committed part.
        setCommittedTurns((prev) =>
          prev.some((t) => t.type === 'agent' && stopRunningTools(t) !== t)
            ? prev.map((t) => (t.type === 'agent' ? stopRunningTools(t) : t))
            : prev,
        );
      }
      if (!inProgressRef.current) return;
      const turn = inProgressRef.current.turn;
      const completed = endRunning ? stopRunningTools(turn) : turn;
      inProgressRef.current = null;
      if (!isEmptyTurn(completed)) setCommittedTurns((prev) => [...prev, completed]);
      setInProgressTurn(null);
    }

    // Time of the event being handled, from the server's envelope. Turns and
    // calls take their times from it, so a reload shows when things happened.
    let eventTime = '';
    let eventAt: number | undefined;
    let eventRecorded = false;
    function read<T>(e: MessageEvent): T | null {
      const parsed = parseEnvelope<T>(e.data);
      if (!parsed) return null;
      eventTime = parsed.time;
      eventAt = parsed.at ?? undefined;
      eventRecorded = RECORDED.has(e.type);
      const current = inProgressRef.current;
      if (current && !current.stamped && eventRecorded && eventTime) {
        current.stamped = true;
        current.turn = { ...current.turn, timestamp: eventTime };
      }
      return parsed.payload;
    }

    function ensureInProgress(): AgentTurn {
      if (!inProgressRef.current) {
        // First event for this agent turn — clear the "pending" gap indicator.
        setIsPending(false);
        const turn: AgentTurn = {
          type: 'agent',
          id: `a-${++turnSeq.current}`,
          timestamp: eventTime,
          elements: [],
        };
        inProgressRef.current = {
          turn,
          stamped: eventRecorded,
        };
      }
      return inProgressRef.current.turn;
    }

    // Mutate the ref immediately (zero re-render cost) and schedule a batched
    // state flush via requestAnimationFrame (~60fps cap). Pass sync=true for
    // structural events (tools, completion) that must render without delay.
    function updateInProgress(updater: (t: AgentTurn) => AgentTurn, sync = false): void {
      if (!inProgressRef.current) return;
      inProgressRef.current = {
        ...inProgressRef.current,
        turn: updater(inProgressRef.current.turn),
      };
      if (sync) {
        syncNow();
      } else if (rafHandleRef.current === null) {
        rafHandleRef.current = requestAnimationFrame(() => {
          rafHandleRef.current = null;
          if (inProgressRef.current) {
            setInProgressTurn({ ...inProgressRef.current.turn });
          }
        });
      }
    }

    function appendElement(el: AgentElement): void {
      ensureInProgress();
      updateInProgress((turn) => ({ ...turn, elements: [...turn.elements, el] }), true);
    }

    // Changes a turn wherever it is; a turn left with nothing to show is dropped.
    function patchTurn(id: string, patch: (turn: AgentTurn) => AgentTurn): void {
      if (inProgressRef.current?.turn.id === id) {
        updateInProgress(patch, true);
        return;
      }
      setCommittedTurns((prev) =>
        prev.flatMap((t) => {
          if (t.type !== 'agent' || t.id !== id) return [t];
          const next = patch(t);
          return isEmptyTurn(next) ? [] : [next];
        }),
      );
    }

    // Changes the words of one streamed piece, or takes it out when `content` is null.
    function patchPiece(turnId: string, index: number, content: string | null): void {
      patchTurn(turnId, (turn) => ({
        ...turn,
        elements: turn.elements.flatMap((el, at) => {
          if (at !== index || (el.kind !== 'text' && el.kind !== 'thinking')) return [el];
          return content === null ? [] : [{ ...el, content }];
        }),
      }));
      if (content !== null) return;
      // What stood after it moved up by one.
      const moveUp = (p: Piece) =>
        p.turnId === turnId && p.index > index ? { ...p, index: p.index - 1 } : p;
      const { text, thinking } = unsettled.current;
      unsettled.current = {
        ...unsettled.current,
        text: text.map(moveUp),
        thinking: thinking.map(moveUp),
      };
    }

    // Recorded text replaces the pieces streamed for it.
    function settleText(recorded: string): void {
      const { text: pieces, textFrom } = unsettled.current;
      unsettled.current = { ...unsettled.current, text: [], textFrom: 0 };
      const settled = settlePieces(
        pieces.map((p) => p.content),
        recorded,
        textFrom,
      );
      if (!settled) {
        appendElement({ kind: 'text', content: recorded });
        return;
      }
      // From the last piece to the first, so a removal does not move the places still to visit.
      for (let i = pieces.length - 1; i >= 0; i--) {
        const { turnId, index, content } = pieces[i];
        const next = settled[i];
        if (next === content) continue;
        patchPiece(turnId, index, next);
      }
    }

    // The same for the turn's reasoning, which is recorded once, when the turn completes.
    function settleThinking(recorded: string): void {
      const pieces = unsettled.current.thinking;
      unsettled.current = { ...unsettled.current, thinking: [] };
      const settled = settlePieces(
        pieces.map((p) => p.content),
        recorded,
      );
      if (!settled) {
        // Where it happened is not recorded: it stands at the start of what is left of the turn.
        ensureInProgress();
        updateInProgress(
          (turn) => ({
            ...turn,
            elements: [{ kind: 'thinking', content: recorded }, ...turn.elements],
          }),
          true,
        );
        return;
      }
      // From the last to the first, as for text.
      for (let i = pieces.length - 1; i >= 0; i--) {
        const { turnId, index, content } = pieces[i];
        if (settled[i] !== content) patchPiece(turnId, index, settled[i]);
      }
    }

    // Apply a change to one tool call, wherever its turn is: a result can land
    // after message_stop flushed the turn, or during replay.
    function patchTool(id: string, patch: (tool: ToolCall) => ToolCall): void {
      const has = (turn: AgentTurn) =>
        turn.elements.some((el) => el.kind === 'tool' && el.tool.id === id);
      const apply = (turn: AgentTurn): AgentTurn =>
        has(turn)
          ? {
              ...turn,
              elements: turn.elements.map((el) =>
                el.kind === 'tool' && el.tool.id === id ? { ...el, tool: patch(el.tool) } : el,
              ),
            }
          : turn;
      if (
        inProgressRef.current?.turn.elements.some((el) => el.kind === 'tool' && el.tool.id === id)
      ) {
        updateInProgress(apply, true);
        return;
      }
      setCommittedTurns((prev) =>
        prev.some((t) => t.type === 'agent' && has(t))
          ? prev.map((t) => (t.type === 'agent' ? apply(t) : t))
          : prev,
      );
    }

    // The agent produced output: it is alive, any provider retry is over, and
    // a queued message whose boundary has passed has been read.
    function agentActed(): void {
      setIsPending(false);
      setRetry(null);
      markDelivered([...queued].filter(([, boundary]) => boundary).map(([id]) => id));
    }

    function markDelivered(delivered: string[]): void {
      if (delivered.length === 0) return;
      for (const id of delivered) queued.delete(id);
      setCommittedTurns((prev) =>
        prev.map((t) =>
          t.type === 'human' && delivered.includes(t.id) ? { ...t, delivery: 'delivered' } : t,
        ),
      );
    }

    // A tool boundary or turn end: queued messages are read before the next output.
    function boundaryPassed(): void {
      for (const id of queued.keys()) queued.set(id, true);
    }

    es.addEventListener('text_delta', (e: MessageEvent) => {
      const payload = read<TextDeltaPayload>(e);
      if (!payload) return;
      agentActed();
      const turn = ensureInProgress();
      const { text: pieces } = unsettled.current;
      const last = pieces.at(-1);
      const index = turn.elements.length - 1;
      const grows = last?.turnId === turn.id && last.index === index;
      const piece = grows
        ? { ...last, content: last.content + payload.delta }
        : { turnId: turn.id, index: index + 1, content: payload.delta };
      unsettled.current = {
        ...unsettled.current,
        text: [...(grows ? pieces.slice(0, -1) : pieces), piece],
      };
      updateInProgress((t) => ({
        ...t,
        elements: [...t.elements.slice(0, piece.index), { kind: 'text', content: piece.content }],
      }));
    });

    es.addEventListener('text_block', (e: MessageEvent) => {
      const payload = read<{ content: string }>(e);
      if (payload?.content) settleText(payload.content);
    });

    es.addEventListener('thinking_delta', (e: MessageEvent) => {
      const payload = read<ThinkingDeltaPayload>(e);
      if (!payload) return;
      agentActed();
      const turn = ensureInProgress();
      const { thinking: pieces } = unsettled.current;
      const last = pieces.at(-1);
      const open = turn.elements.at(-1);
      // It goes on where it is until the agent writes or calls something.
      const grows =
        open?.kind === 'thinking' &&
        last?.turnId === turn.id &&
        last.index === turn.elements.length - 1;
      const index = grows ? last.index : turn.elements.length;
      const content = (grows ? last.content : '') + payload.delta;
      unsettled.current = {
        ...unsettled.current,
        thinking: [...(grows ? pieces.slice(0, -1) : pieces), { turnId: turn.id, index, content }],
      };
      const el: AgentElement = {
        ...(grows ? open : { kind: 'thinking', startedAt: eventAt, since: Date.now() }),
        content,
        endedAt: eventAt,
      };
      updateInProgress((t) => ({ ...t, elements: [...t.elements.slice(0, index), el] }));
    });

    es.addEventListener('tool_use', (e: MessageEvent) => {
      const payload = read<ToolUsePayload>(e);
      if (!payload) return;
      if (!payload.parent_tool_use_id) {
        agentActed();
        // The text before a call ends with it; the text of a subagent is never shown.
        unsettled.current = { ...unsettled.current, text: [], textFrom: 0 };
      }
      const el: AgentElement = {
        kind: 'tool',
        tool: {
          id: payload.id,
          name: payload.name,
          input: payload.input ?? {},
          status: 'running',
          result: '',
          parentId: payload.parent_tool_use_id || undefined,
          startedAt: eventAt,
          receivedAt: Date.now(),
          ...(Date.now() - openedAt.current > REPLAY_MS && { live: true }),
        },
      };
      // A subagent whose Agent call a mid-turn message moved into a committed
      // part keeps its calls with that call, so they still nest under it.
      const parent = payload.parent_tool_use_id;
      if (parent && splitToolIds.current.has(parent)) {
        setCommittedTurns((prev) =>
          prev.map((t) =>
            t.type === 'agent' && t.elements.some((x) => x.kind === 'tool' && x.tool.id === parent)
              ? { ...t, elements: [...t.elements, el] }
              : t,
          ),
        );
      } else {
        appendElement(el);
      }
      // A tool_use block means the model just finished an LLM call (its usage
      // row is now written) — refresh the meter so spend climbs mid-turn.
      scheduleUsageRefresh();
    });

    es.addEventListener('tool_result', (e: MessageEvent) => {
      const payload = read<ToolResultPayload>(e);
      if (!payload) return;
      // Only the main thread reads queued messages; a subagent's result is not its boundary.
      if (!payload.parent_tool_use_id) boundaryPassed();
      const result =
        typeof payload.content === 'string'
          ? payload.content
          : JSON.stringify(payload.content ?? '');
      const endedAt = eventAt;
      patchTool(payload.tool_use_id, (tool) => ({
        ...tool,
        status: payload.is_error ? 'error' : 'done',
        result,
        truncated: payload.truncated || undefined,
        originalBytes: payload.original_bytes,
        endedAt,
      }));
    });

    es.addEventListener('api_retry', (e: MessageEvent) => {
      const payload = read<ApiRetryPayload>(e);
      if (!payload) return;
      setRetry({
        attempt: payload.attempt,
        maxRetries: payload.max_retries,
        error: payload.error ?? '',
      });
    });

    es.addEventListener('sandbox_status', (e: MessageEvent) => {
      const payload = read<SandboxStatusPayload>(e);
      if (!payload) return;
      setSandboxStarting(SANDBOX_STARTING.has(payload.phase));
      setSandboxWaiting(payload.message?.startsWith('waiting for') ? payload.message : undefined);
    });

    es.addEventListener('agent_waking', () => setAgentWaking(true));

    es.addEventListener('sandbox_environment', (e: MessageEvent) => {
      const payload = read<SandboxEnvironmentPayload>(e);
      if (payload?.image) setSandbox(payload);
    });

    es.addEventListener('sandbox_setup', (e: MessageEvent) => {
      const payload = read<SandboxSetupPayload>(e);
      if (!payload?.status) return;
      appendElement({
        kind: 'notice',
        message: setupLine(payload, localTimeZone()),
        ...(payload.status === 'failed' && { tone: 'error' as const }),
        ...(payload.output && { output: payload.output }),
      });
    });

    es.addEventListener('message_complete', (e: MessageEvent) => {
      const payload = read<MessageCompletePayload>(e);

      if (payload) {
        // The recorded text after the last call. It is all a replay has, and it repairs streamed
        // text that lost pieces with its connection.
        if (payload.text) settleText(payload.text);
        if (payload.thinking) settleThinking(payload.thinking);
        // A partial turn stays open: the turn_stopped or run_error that follows
        // closes it, so its marker lands in the same turn as its text.
        if (payload.interrupted) return;
      }

      boundaryPassed();
      flushInProgress();
      // Turn complete — refresh the meter (throttled; the terminal/idle
      // run_state handler does a final exact true-up).
      scheduleUsageRefresh();
    });

    es.addEventListener('turn_stopped', (e: MessageEvent) => {
      const stop = read<{ reason: string }>(e);
      if (!stop) return;
      ensureInProgress();
      updateInProgress(
        (turn) => ({
          ...turn,
          elements: [
            ...turn.elements.map((el) =>
              el.kind === 'tool' && el.tool.status === 'running'
                ? { ...el, tool: { ...el.tool, status: 'stopped' as const } }
                : el,
            ),
            stop.reason === 'guardrail'
              ? { kind: 'stopped' as const, byGuardrail: true }
              : { kind: 'stopped' as const },
          ],
        }),
        true,
      );
      flushInProgress();
      setRetry(null);
      setSandboxStarting(false);
    });

    es.addEventListener('guardrail_warning', (e: MessageEvent) => {
      const payload = read<GuardrailWarningPayload>(e);
      if (!payload) return;
      appendElement({ kind: 'notice', message: guardrailMessage(payload, productName) });
    });

    es.addEventListener('message_stop', () => {
      // message_stop signals streaming ended; message_complete flushes. No-op here.
    });

    es.addEventListener('run_state', (e: MessageEvent) => {
      const payload = read<RunStatePayload>(e);
      if (!payload?.state) return;
      // Flush any in-progress turn when the run goes idle (e.g. after an interrupt).
      // This ensures the interrupted turn is committed before any follow-up human
      // message is appended, and clears the streaming/busy indicators.
      if (payload.state === 'idle' || ENDED.has(payload.state)) {
        // The run settled with the message in hand: a runtime that reads a
        // message within the turn (Codex, Evo) may produce nothing after it.
        markDelivered([...queued.keys()]);
        flushInProgress(true);
        // An idle run has recorded all of its turn. An ended one may still be recording it.
        if (payload.state === 'idle') unsettled.current = NOTHING_UNSETTLED;
        setIsPending(false);
        setRetry(null);
        setSandboxStarting(false);
        // Final true-up of the usage meter when the run settles (terminal or
        // idle between turns) — catches any spend the last turn added.
        loadUsage();
        // An ended run has its end time and final totals; re-read them.
        if (payload.state !== 'idle') loadRun();
      }
      if (payload.state === 'budget_exhausted') setBudgetStop(payload.budget ?? null);
      runStateRef.current = payload.state;
      setRunState(payload.state);
    });

    // The platform records the text before a message on its own, so the text recorded next covers
    // only what is drawn after the message.
    function messageRecorded(): void {
      const current = inProgressRef.current?.turn.id;
      const { text: pieces } = unsettled.current;
      unsettled.current = {
        ...unsettled.current,
        textFrom: pieces.filter((p) => p.turnId !== current).length,
      };
    }

    es.addEventListener('human_message', (e: MessageEvent) => {
      const payload = read<HumanMessagePayload>(e);
      if (!payload?.content) return;
      // Skip if we sent this message ourselves (already optimistically rendered).
      // Only this viewer's own echo replaces their pending bubble; the same words from someone else are theirs.
      const mine = !payload.sender || payload.sender.id === userRef.current?.sub;
      const idx = mine ? pendingHumanMessages.current.indexOf(payload.content) : -1;
      if (idx !== -1) {
        pendingHumanMessages.current.splice(idx, 1);
        // The optimistic bubble takes the server's time from its echo.
        const time = eventTime;
        setCommittedTurns((prev) => {
          const at = prev.findIndex(
            (t) => t.type === 'human' && t.content === payload.content && !t.timestamp,
          );
          if (at === -1) return prev;
          const next = [...prev];
          const sent = next[at] as Extract<Turn, { type: 'human' }>;
          next[at] = {
            ...sent,
            mentions: payload.mentions ?? sent.mentions,
            timestamp: time,
            sender: payload.sender ?? sent.sender,
          };
          return next;
        });
        messageRecorded();
        return;
      }
      appendHuman({
        type: 'human',
        id: `h-${++turnSeq.current}`,
        content: payload.content,
        mentions: payload.mentions,
        timestamp: eventTime,
        sender: payload.sender,
        event: payload.event,
      });
      messageRecorded();
    });

    // A routed trigger sends a later delivery to a run already working on it.
    es.addEventListener('trigger_message', (e: MessageEvent) => {
      const payload = read<TriggerMessagePayload>(e);
      if (!payload?.content) return;
      appendHuman({
        type: 'human',
        id: `h-${++turnSeq.current}`,
        content: payload.content,
        timestamp: eventTime,
        fromTrigger: payload.trigger_name || payload.trigger_id || 'a trigger',
        ...(payload.sender && { triggerSender: payload.sender }),
        event: payload.event,
      });
      messageRecorded();
    });

    es.addEventListener('run_error', (e: MessageEvent) => {
      const payload = read<RunErrorPayload>(e);
      if (!payload) return;
      setRetry(null);
      // The message of an error that ended the run is written for a person.
      const friendly = payload.ended ? undefined : runErrorMessage(payload.code, productName);
      // A lost sandbox does not end the turn: the agent carries on, so the
      // error sits in the turn where it happened.
      if (TURN_CONTINUES.has(payload.code) && !payload.ended && inProgressRef.current) {
        appendElement({ kind: 'notice', tone: 'error', message: friendly ?? payload.message });
        return;
      }
      flushInProgress(true);
      setIsPending(false);
      const time = eventTime;
      const id = `err-${++turnSeq.current}`;
      setCommittedTurns((prev) => [
        ...prev,
        {
          type: 'error' as const,
          id,
          timestamp: time,
          code: payload.code,
          message: friendly ?? payload.message,
          detail: friendly ? payload.message : undefined,
        },
      ]);
      // Run state comes only from run_state events: most errors end a turn,
      // not the run, and the backend reports the run's state separately.
    });

    return () => {
      es.close();
      if (rafHandleRef.current !== null) {
        cancelAnimationFrame(rafHandleRef.current);
        rafHandleRef.current = null;
      }
      if (usageRefresh.timer !== null) {
        clearTimeout(usageRefresh.timer);
        usageRefresh.timer = null;
      }
    };
    // reconnectKey is in the dep array so calling reconnect() (which bumps it)
    // tears down the current EventSource and opens a fresh one. loadUsage /
    // scheduleUsageRefresh are stable per runId, so they never re-subscribe the
    // stream on their own.
  }, [runId, reconnectKey, loadUsage, loadRun, scheduleUsageRefresh, appendHuman, productName]);

  function reconnect(): void {
    // Clear accumulated turns before opening a fresh EventSource. The new
    // connection carries no Last-Event-ID, so the backend replays the full
    // event log from seq 0; without resetting first, that replay would append
    // the entire history on top of the existing turns and duplicate every turn.
    // Wiping here lets the replay deterministically rebuild the transcript.
    // (The browser's own auto-reconnect on transient drops resumes via
    // Last-Event-ID and never calls this, so it is unaffected.)
    if (rafHandleRef.current !== null) {
      cancelAnimationFrame(rafHandleRef.current);
      rafHandleRef.current = null;
    }
    inProgressRef.current = null;
    unsettled.current = NOTHING_UNSETTLED;
    pendingHumanMessages.current = [];
    queuedRef.current.clear();
    splitToolIds.current.clear();
    setCommittedTurns([]);
    setInProgressTurn(null);
    setIsPending(false);
    setConnectionStatus('connecting');
    setReconnectKey((k) => k + 1);
  }

  function addHumanMessage(content: string, draft?: MentionFieldValue): void {
    const mentions = draft && draft.mentions.length > 0 ? mentionsOf(draft) : undefined;
    pendingHumanMessages.current.push(content);
    humanSeq.current += 1;
    const id = `h-sent-${humanSeq.current}`;
    // Claude Code reads a message sent mid-turn at its next tool boundary, so
    // it is shown queued until the agent acts after one.
    const agentWorking = runStateRef.current === 'active' || inProgressRef.current !== null;
    if (agentWorking) queuedRef.current.set(id, false);
    const turn: Turn = {
      type: 'human',
      id,
      content,
      mentions,
      timestamp: '',
      delivery: agentWorking ? 'queued' : undefined,
      sender: user ? { id: user.sub, type: 'USER', name: user.name || user.email } : undefined,
    };
    setIsPending(true);
    appendHuman(turn);

    const fail = (error: string) => {
      const i = pendingHumanMessages.current.indexOf(content);
      if (i !== -1) pendingHumanMessages.current.splice(i, 1);
      queuedRef.current.delete(id);
      setIsPending(false);
      setCommittedTurns((prev) =>
        prev.map((t) => (t.id === id ? { ...t, delivery: 'failed' as const, error } : t)),
      );
    };
    void fetch(`/api/agents/runs/${runId}/messages`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ content, ...(mentions && { mentions }) }),
    })
      .then(async (res) => {
        if (res.ok) return;
        const body = (await res.json().catch(() => ({}))) as {
          code?: string;
          message?: string;
          details?: Record<string, unknown>;
        };
        if (res.status === 409 && body.details?.reason === 'run_closed') {
          // Not a failed message: it goes back to the composer, which offers a new run.
          fail('');
          setCommittedTurns((prev) => prev.filter((t) => t.id !== id));
          setReturned({ draft: draft ?? { text: content, mentions: [] }, error: null });
          setRefusedAsEnded(true);
          return;
        }
        if (draft && mentions && TAG_REFUSED.has(res.status)) {
          fail('');
          setCommittedTurns((prev) => prev.filter((t) => t.id !== id));
          const refusal = refusalOf(body.details);
          setReturned({
            draft: refusal ? markTag(draft, refusal.key, refusal.reason) : draft,
            error: refusal
              ? refusalText(refusal)
              : (body.message ?? `The message was not sent (${res.status}).`),
          });
          return;
        }
        fail(body.message ?? `The message was not sent (${res.status}).`);
      })
      .catch(() => fail('The message was not sent: the server could not be reached.'));
  }

  function retryLoad(): void {
    setLoadError(null);
    setLoadKey((k) => k + 1);
    reconnect();
  }

  function halt(action: 'interrupt' | 'end', word: 'stop' | 'end', done: string): Promise<void> {
    setStopError(null);
    return fetch(`/api/agents/runs/${runId}/${action}`, { method: 'POST' })
      .then(async (res) => {
        if (res.ok) return;
        const body = (await res.json().catch(() => ({}))) as { message?: string };
        setStopError(
          res.status === 403
            ? `You cannot ${word} this run.`
            : (body.message ?? `The run was not ${done} (${res.status}).`),
        );
      })
      .catch(() => setStopError(`The run was not ${done}: the server could not be reached.`));
  }

  function interruptRun(): void {
    void halt('interrupt', 'stop', 'stopped');
  }

  function endRun(): void {
    setIsEnding(true);
    void halt('end', 'end', 'ended').finally(() => setIsEnding(false));
  }

  // Events recorded after a run ended are drawn as they come, with nothing left at work.
  const ended = runState !== null && ENDED.has(runState);
  const allTurns = useMemo<Turn[]>(() => {
    const turns = inProgressTurn ? [...committedTurns, inProgressTurn] : committedTurns;
    return ended ? turns.map((t) => (t.type === 'agent' ? stopRunningTools(t) : t)) : turns;
  }, [committedTurns, inProgressTurn, ended]);
  const isBusy = runState === 'starting' || runState === 'active';
  const isStarting = runState === 'pending' || runState === 'starting';

  return {
    runId,
    slug,
    run,
    agentType,
    earlierRuns,
    earlierRunsError,
    budgetStop,
    sandbox,
    canSteer,
    loadError,
    loadStatus,
    retryLoad,
    stopError,
    traceUrl,
    runState,
    turns: allTurns,
    isStreaming: !ended && inProgressTurn !== null,
    isPending,
    isStarting,
    isBusy,
    connectionStatus,
    liveActivity: isBusy
      ? deriveActivity(
          allTurns,
          retry,
          sandboxStarting,
          agentWaking && runState === 'starting',
          inProgressTurn?.elements.at(-1)?.kind === 'text',
          sandboxWaiting,
        )
      : null,
    spentUsd,
    addHumanMessage,
    returned,
    refusedAsEnded,
    interruptRun,
    endRun,
    isEnding,
    reconnect,
  };
}

// ── Helpers ───────────────────────────────────────────────────────────────────

function isEmptyTurn(turn: AgentTurn): boolean {
  return turn.elements.length === 0;
}

function stopRunningTools(turn: AgentTurn): AgentTurn {
  if (!turn.elements.some((el) => el.kind === 'tool' && el.tool.status === 'running')) return turn;
  return {
    ...turn,
    elements: turn.elements.map((el) =>
      el.kind === 'tool' && el.tool.status === 'running'
        ? { ...el, tool: { ...el.tool, status: 'stopped' as const } }
        : el,
    ),
  };
}

const TURN_CONTINUES = new Set(['sandbox_lost']);

/** The friendly text for a run error code, if it has one. */
function runErrorMessage(code: string, productName: string): string | undefined {
  switch (code) {
    case 'sandbox_lost':
      return 'The sandbox was lost. Files in the workspace are kept; anything elsewhere in the sandbox is gone.';
    case 'loop_detected':
      return `${productName} paused this run because the agent was repeating itself. Reply to continue.`;
    default:
      return undefined;
  }
}

function guardrailMessage(p: GuardrailWarningPayload, productName: string): string {
  const what =
    p.kind === 'wait_rearm'
      ? `${p.tool} re-armed ${p.count} times with no new output`
      : `${p.tool} called ${p.count} times with the same input`;
  return `${productName} asked the agent to change approach: ${what}.`;
}

/**
 * What the status line shows, in order of what the user most needs to know: a
 * provider retry, the agent waking, a sandbox starting, the running main-thread tool, its words, or
 * thinking.
 */
export function deriveActivity(
  turns: Turn[],
  retry: { attempt: number; maxRetries: number; error: string } | null,
  sandboxStarting: boolean,
  agentWaking = false,
  writing = false,
  sandboxWaiting?: string,
): LiveActivity {
  if (retry) return { kind: 'retry', ...retry };
  if (agentWaking) return { kind: 'waking' };
  if (sandboxStarting) return { kind: 'sandbox', waiting: sandboxWaiting };
  // Calls left running by an earlier turn are marked stopped when it settles,
  // so the latest running call is live, however many messages were sent since.
  let current: ToolCall | undefined;
  for (let i = turns.length - 1; i >= 0 && !current; i--) {
    const t = turns[i];
    if (t.type !== 'agent') continue;
    current = t.elements
      .flatMap((el) => (el.kind === 'tool' && el.tool.status === 'running' ? [el.tool] : []))
      .filter((tool) => !tool.parentId)
      .at(-1);
  }
  if (current) return { kind: 'tool', tool: current };
  return { kind: writing ? 'writing' : 'thinking' };
}

/**
 * Unwraps an SSE event: `{"at": <RFC 3339>, "payload": <event>}`. `at` is the
 * server's time for the event; `time` is it as local HH:MM:SS. A bare payload
 * (a keelgate-agents that predates the envelope) parses with no time.
 */
export function parseEnvelope<T>(
  data: string,
): { payload: T; time: string; at: number | null } | null {
  let parsed: unknown;
  try {
    parsed = JSON.parse(data);
  } catch {
    return null;
  }
  if (parsed && typeof parsed === 'object' && 'at' in parsed && 'payload' in parsed) {
    const env = parsed as { at: string; payload: T };
    const at = new Date(env.at).getTime();
    if (Number.isNaN(at)) return { payload: env.payload, time: '', at: null };
    return { payload: env.payload, time: new Date(at).toTimeString().slice(0, 8), at };
  }
  return { payload: parsed as T, time: '', at: null };
}
