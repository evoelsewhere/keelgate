'use client';

/**
 * @tier 3 — chat-scoped. Starts a run of any agent from one composer, then hands over to that run's
 * page without a reload. The viewer's own runs sit in the left pane.
 */

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useEffect, useRef, useState, type RefObject } from 'react';
import {
  Button,
  EmptyState,
  Icon,
  SidePanel,
  SidePanelAccessibleTitle,
  Stack,
  Text,
  Textarea,
  TooltipProvider,
} from '@keelgate/hades';
import { AgentAvatar, useMediaQuery } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { AgentTypeRow as Agent } from '@keelgate/app/(dashboard)/agents/_types';
import { fetchStartRun } from '@keelgate/app/(dashboard)/agents/_services/agents-api';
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
  fieldStyle,
  SendButton,
} from '@keelgate/app/(chat)/agents/[slug]/runs/[runId]/_components/run-composer';
import { useActiveAgents } from '../_hooks/use-active-agents';
import { useOwnRuns } from '../_hooks/use-own-runs';
import { handOver } from '../_lib/hand-over';
import { selectAgent } from '../_lib/select-agent';
import { AgentNote } from './agent-note';
import { AgentPicker } from './agent-picker';
import { HeadingReveal } from './heading-reveal';
import { HistoryPane } from './history-pane';

/** The run page's composer frame with the agent to start in its footer. */
function NewRunComposer({
  agents,
  agent,
  text,
  onText,
  onAgent,
  onStart,
  frameRef,
  phone,
}: {
  /** Null while the agents load. */
  agents: Agent[] | null;
  agent: Agent | null;
  /** The task, which the page keeps so that a second read of the agents does not lose it. */
  text: string;
  onText: (text: string) => void;
  onAgent: (a: Agent) => void;
  /** Starts the run. Resolves to an error to show, or null once it started. */
  onStart: (task: string) => Promise<string | null>;
  frameRef: RefObject<HTMLDivElement | null>;
  /** A phone's field is 16px so iOS does not zoom the page on focus. */
  phone: boolean;
}) {
  const [sending, setSending] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // The field takes the task before the agent is known; only sending waits for it.
  const locked = !!agent && !agent.canRun;
  const ready = !!agent?.canRun && !!text.trim() && !sending;
  // A touch keyboard sends from its own button, and has no Shift+Enter to tell apart.
  const keys = useMediaQuery('(min-width: 768px) and (pointer: fine)');
  // A started run leaves the page, so the composer stays sending until then.
  const send = async () => {
    if (!ready) return;
    setSending(true);
    const failed = await onStart(text.trim()).catch(() => 'Something went wrong.');
    setError(failed);
    if (failed) setSending(false);
  };
  return (
    <Stack gap="snug">
      <Stack ref={frameRef} overflow="hidden" style={BOX}>
        <Stack gap="snug" style={{ padding: '14px 10px 10px 14px' }}>
          <Textarea
            variant="bare"
            autoResize
            rows={3}
            maxRows={14}
            autoFocus
            value={text}
            disabled={locked}
            aria-label="Describe the task"
            onChange={(e) => onText(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
                e.preventDefault();
                void send();
              }
            }}
            placeholder={locked ? `You cannot start ${agent.name}` : 'Describe the task'}
            style={fieldStyle(phone)}
          />
          <Stack direction="horizontal" align="center" gap="tight">
            <AgentPicker agents={agents} value={agent} onChange={onAgent} />
            <Stack grow />
            {keys && !!text && !locked && (
              <Text as="span" size="caption" color="subtle">
                Enter to send
              </Text>
            )}
            <SendButton ready={ready} onClick={() => void send()} />
          </Stack>
        </Stack>
      </Stack>
      {error && (
        <Text size="caption" color="status-error" role="alert" style={{ padding: '0 14px' }}>
          {error}
        </Text>
      )}
      <AgentNote agent={agent} phone={phone} />
    </Stack>
  );
}

/** `agentSlug` selects an agent from the page's address. */
export function ChatPage({
  agentSlug,
  height = '100dvh',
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
  const [task, setTask] = useState('');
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
  const start = async (task: string) => {
    if (!agent) return 'Choose an agent to start.';
    const result = await fetchStartRun(agent.id, { task });
    if (result.error || !result.run) return result.error ?? 'The run did not start.';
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
                        text={task}
                        onText={setTask}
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
