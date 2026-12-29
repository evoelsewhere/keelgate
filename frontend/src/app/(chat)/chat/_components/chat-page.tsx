'use client';

/**
 * @tier 3 — chat-scoped. Starts a run of any agent from one composer, then hands over to that run's
 * page without a reload. The viewer's own runs sit in the left pane.
 */

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useCallback, useEffect, useMemo, useRef, useState, type RefObject } from 'react';
import {
  Button,
  EMPTY_MENTION_VALUE,
  EmptyState,
  Icon,
  SidePanel,
  SidePanelAccessibleTitle,
  Stack,
  Text,
  TooltipProvider,
  type MentionFieldValue,
} from '@keelgate/hades';
import { AgentAvatar, useMediaQuery } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { AgentTypeRow as Agent } from '@keelgate/app/(dashboard)/agents/_types';
import { fetchModels, fetchStartRun } from '@keelgate/app/(dashboard)/agents/_services/agents-api';
import type { ModelObject, StartRunRequest } from '@keelgate/shared/api';
import {
  useHasScope,
  useSession,
  useTenantLocked,
} from '@keelgate/app/(dashboard)/_components/permissions-provider';
import {
  RunLayoutContext,
  useOwnLayout,
} from '@keelgate/app/(chat)/agents/[slug]/runs/[runId]/_lib/run-layout';
import {
  READING_WIDTH,
  TOUCH,
} from '@keelgate/app/(chat)/agents/[slug]/runs/[runId]/_lib/run-styles';
import {
  BOX,
  SendButton,
} from '@keelgate/app/(chat)/agents/[slug]/runs/[runId]/_components/run-composer';
import { Composer } from '../../_components/composer';
import {
  markTag,
  mentionsOf,
  refusalOf,
  refusalText,
  sendBlocker,
  trimmed,
  unusableTags,
} from '../../_lib/tags';
import { useTagSearch } from '../../_lib/use-tag-search';
import { offeredModels, runFields, takesRunChoice, type RunChoice } from '../_lib/run-model';
import { useActiveAgents } from '../_hooks/use-active-agents';
import { useOwnRuns } from '../_hooks/use-own-runs';
import { carriedDraft, forgetCarriedDraft, handOver } from '../_lib/hand-over';
import { selectAgent } from '../_lib/select-agent';
import { AgentNote } from './agent-note';
import { AgentPicker } from './agent-picker';
import { HeadingReveal } from './heading-reveal';
import { HistoryPane } from './history-pane';
import { ModelButton } from './model-button';

interface StartFailure {
  error: string;
  details?: Record<string, unknown> | undefined;
}

/** What the page keeps of a run not yet started, so that a second read of the agents loses none. */
interface Draft {
  task: MentionFieldValue;
  /** The model and effort chosen for the run of one agent. */
  choice: (RunChoice & { agentId: string }) | null;
}

/** The models a new run of the agent can be given; null until they are read. */
function useRunModels(agent: Agent | null): ModelObject[] | null {
  const { scopes } = useSession();
  const [models, setModels] = useState<ModelObject[] | null>(null);
  const wanted = !!agent?.canRun;
  useEffect(() => {
    if (!wanted) return;
    let gone = false;
    // Without the list the button stays off and the run takes the agent's model.
    void fetchModels().then(({ data, error }) => {
      if (!gone && !error) setModels(data);
    });
    return () => {
      gone = true;
    };
  }, [wanted]);
  return useMemo(
    () => (agent?.modelId && models ? offeredModels(models, agent, scopes) : null),
    [agent, models, scopes],
  );
}

/** The run page's composer frame with the agent to start and its model in its footer. */
function NewRunComposer({
  agents,
  agent,
  draft,
  onDraft,
  onAgent,
  onStart,
  frameRef,
  phone,
}: {
  /** Null while the agents load. */
  agents: Agent[] | null;
  agent: Agent | null;
  draft: Draft;
  onDraft: (next: (current: Draft) => Draft) => void;
  onAgent: (a: Agent) => void;
  /** Starts the run. Resolves to what to show, or null once it started. */
  onStart: (request: StartRunRequest) => Promise<StartFailure | null>;
  frameRef: RefObject<HTMLDivElement | null>;
  phone: boolean;
}) {
  const [sending, setSending] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const task = draft.task;
  const setTask = useCallback(
    (next: (current: MentionFieldValue) => MentionFieldValue) =>
      onDraft((d) => ({ ...d, task: next(d.task) })),
    [onDraft],
  );
  // The field takes the task before the agent is known; only sending waits for it.
  const locked = !!agent && !agent.canRun;
  const ready = !!agent?.canRun && !!task.text.trim() && !sending;
  // A touch keyboard sends from its own button, and has no Shift+Enter to tell apart.
  const keys = useMediaQuery('(min-width: 768px) and (pointer: fine)');
  const agentId = agent?.canRun ? agent.id : undefined;
  const search = useTagSearch(agentId);
  const models = useRunModels(agent);
  const choice = draft.choice?.agentId === agent?.id ? draft.choice : null;

  // Tags picked for one agent are looked up again for another, and marked when it cannot use them.
  const taggedFor = useRef(agentId);
  const taskRef = useRef(task);
  useEffect(() => {
    taskRef.current = task;
  });
  useEffect(() => {
    const before = taggedFor.current;
    taggedFor.current = agentId ?? before;
    if (!agentId || !before || before === agentId) return;
    const controller = new AbortController();
    unusableTags(agentId, taskRef.current, controller.signal).then(
      (marks) => {
        if (controller.signal.aborted || marks.size === 0) return;
        setTask((t) => [...marks].reduce((v, [key, why]) => markTag(v, key, why), t));
      },
      () => undefined,
    );
    return () => controller.abort();
  }, [agentId, setTask]);

  // A started run leaves the page, so the composer stays sending until then.
  const send = async () => {
    if (!ready || !agent) return;
    const message = trimmed(task);
    const blocker = sendBlocker(message);
    setError(blocker);
    if (blocker) return;
    setSending(true);
    const mentions = mentionsOf(message);
    const failed = await onStart({
      task: message.text,
      ...(mentions.length > 0 && { mentions }),
      ...(takesRunChoice(agent) ? runFields(choice, agent) : {}),
    }).catch((): StartFailure => ({ error: 'Something went wrong.' }));
    if (!failed) return;
    const refusal = refusalOf(failed.details);
    if (refusal) setTask((t) => markTag(t, refusal.key, refusal.reason));
    setError(refusal ? refusalText(refusal) : failed.error);
    setSending(false);
  };
  return (
    <Stack gap="snug">
      <Stack ref={frameRef} overflow="hidden" style={BOX}>
        <Composer
          value={task}
          onChange={(next) => {
            if (next.text !== task.text) setError(null);
            setTask(() => next);
          }}
          onSubmit={() => void send()}
          aria-label="Describe the task"
          placeholder={
            locked ? `You cannot start ${agent.name}` : 'Describe the task. Type @ to tag.'
          }
          disabled={locked}
          autoFocus
          minRows={3}
          maxRows={14}
          search={search}
          phone={phone}
          error={error}
          tools={
            <>
              <AgentPicker
                agents={agents}
                value={agent}
                onChange={(next) => {
                  // What was said about the last agent's tags does not hold for this one.
                  setError(null);
                  setTask((t) => ({
                    ...t,
                    mentions: t.mentions.map((m) => ({ ...m, invalid: undefined })),
                  }));
                  onAgent(next);
                }}
              />
              {agent?.canRun && (
                <ModelButton
                  key={agent.id}
                  agent={agent}
                  models={models}
                  choice={choice}
                  onChoice={(next) =>
                    onDraft((d) => {
                      const current = d.choice?.agentId === agent.id ? d.choice : null;
                      const chosen = next(current);
                      return { ...d, choice: chosen && { ...chosen, agentId: agent.id } };
                    })
                  }
                  phone={phone}
                />
              )}
            </>
          }
          end={
            <>
              {keys && !!task.text && !locked && (
                <Text as="span" size="caption" color="subtle" style={{ whiteSpace: 'nowrap' }}>
                  Enter to send
                </Text>
              )}
              <SendButton ready={ready} onClick={() => void send()} />
            </>
          }
        />
      </Stack>
      <AgentNote agent={agent} phone={phone} />
    </Stack>
  );
}

/** `agentSlug` selects an agent from the page's address. */
export function ChatPage({
  agentSlug,
  height = 'var(--page-height, 100dvh)',
}: {
  agentSlug?: string;
  height?: string;
}) {
  const { user, loaded: sessionLoaded } = useSession();
  const firstName = user?.name.trim().split(/\s+/)[0] || undefined;
  const own = useOwnRuns();
  const { agents, retry } = useActiveAgents();
  const locked = useTenantLocked();
  const canCreateDelegated = useHasScope('agents:types:delegated:write');
  const canCreateAutonomous = useHasScope('agents:types:autonomous:write');
  const canCreate = (canCreateDelegated || canCreateAutonomous) && !locked;
  const [draft, setDraft] = useState<Draft>(() => ({
    task: carriedDraft() ?? EMPTY_MENTION_VALUE,
    choice: null,
  }));
  useEffect(forgetCarriedDraft, []);
  const [picked, setPicked] = useState<Agent | null>(null);
  const [drawer, setDrawer] = useState(false);
  const router = useRouter();
  const frameRef = useRef<HTMLDivElement>(null);

  // The page lays out by its own width, as the run page does, so the pane folds at the same sizes.
  const [layout, rootRef] = useOwnLayout();

  // A start that returns after the viewer left must not pull them to the run.
  const left = useRef(false);
  useEffect(() => {
    left.current = false;
    return () => {
      left.current = true;
    };
  }, []);

  // Which agent to start with depends on the runs too.
  const agent =
    picked ?? (agents && own.loaded ? selectAgent(agents.list, own.runs, agentSlug) : null);
  const failed = agents?.error;
  const none = !!agents && !failed && agents.list.length === 0;

  // The run's page replaces this one in history. The composer's box goes with it, so it moves.
  const start = async (request: StartRunRequest): Promise<StartFailure | null> => {
    if (!agent) return { error: 'Choose an agent to start.' };
    const result = await fetchStartRun(agent.id, request);
    if (result.error || !result.run) {
      return { error: result.error ?? 'The run did not start.', details: result.details };
    }
    if (left.current) return null;
    const from = frameRef.current?.getBoundingClientRect();
    handOver(result.run.id, { own, ...(from ? { enter: { from, layout } } : {}) });
    router.replace(APP_ROUTES.agents.chatRun(agent.slug, result.run.id));
    return null;
  };

  const wide = layout === 'wide';
  const phone = layout === 'phone';
  return (
    <RunLayoutContext.Provider value={layout}>
      <TooltipProvider>
        <Stack
          ref={rootRef}
          direction="horizontal"
          gap="none"
          overflow="hidden"
          position="relative"
          style={{ height, background: 'var(--color-background)' }}
        >
          {wide && <HistoryPane own={own} />}
          <Stack grow minWidth="none" gap="none" overflow="hidden" style={{ height }}>
            {!wide && (
              <Stack
                direction="horizontal"
                style={{ padding: phone ? '14px 16px 0' : '22px 32px 0' }}
              >
                <Button
                  size={phone ? 'icon' : 'icon-sm'}
                  variant="ghost"
                  aria-label="Your runs"
                  onClick={() => setDrawer(true)}
                  {...(phone && { style: TOUCH })}
                >
                  <Icon name="panel-left" size="2xs" label="" />
                </Button>
              </Stack>
            )}
            {/* The heading and composer sit a little above the middle, where the eye lands on an empty page. */}
            <Stack grow justify="center" style={{ padding: phone ? '0 12px 10vh' : '0 32px 12vh' }}>
              <Stack
                gap="relaxed"
                style={{ maxWidth: READING_WIDTH, width: '100%', margin: '0 auto' }}
              >
                {none ? (
                  <EmptyState
                    page
                    bare
                    icon="bot"
                    title="No agents to start yet"
                    description={
                      canCreate ? 'Create one to give it work.' : 'Ask an admin for access to one.'
                    }
                    action={
                      <Button variant="outline" size="sm" asChild>
                        <Link href={canCreate ? APP_ROUTES.agents.new : APP_ROUTES.agents.list}>
                          {canCreate ? 'New agent' : 'View agents'}
                        </Link>
                      </Button>
                    }
                  />
                ) : (
                  <>
                    {/* Whoever the composer below would start; its room is kept until it is known. */}
                    <Stack align="center" style={{ minHeight: 72 }}>
                      {agent && <AgentAvatar slug={agent.slug} size={72} live />}
                    </Stack>
                    {/* A late session adds the name; the words already shown do not play again. */}
                    <HeadingReveal name={sessionLoaded ? firstName : undefined} />
                    {failed ? (
                      <EmptyState
                        bare
                        icon="triangle-alert"
                        title="Agents did not load"
                        description={failed}
                        action={
                          <Button variant="outline" size="sm" onClick={retry}>
                            Try again
                          </Button>
                        }
                      />
                    ) : (
                      <NewRunComposer
                        agents={agents?.list ?? null}
                        agent={agent}
                        draft={draft}
                        onDraft={setDraft}
                        onAgent={setPicked}
                        onStart={start}
                        frameRef={frameRef}
                        phone={phone}
                      />
                    )}
                  </>
                )}
              </Stack>
            </Stack>
          </Stack>
          <SidePanel
            side="left"
            width={320}
            open={drawer && !wide}
            onClose={() => setDrawer(false)}
          >
            <SidePanelAccessibleTitle>Your runs</SidePanelAccessibleTitle>
            <HistoryPane own={own} drawer />
          </SidePanel>
        </Stack>
      </TooltipProvider>
    </RunLayoutContext.Provider>
  );
}
