'use client';

/** @tier 3 · agents/[slug]-scoped. Detail page: identity header, the tabs and the Configure modal.
 * The URL's `tab` picks the tab; on the
 * Runs tab `grader`, `question` and `verdict` filter runs by grade, and on the Grades tab
 * `grader` opens that Grader. On the Evals tab `trial` opens a comparison, and `compare` the form for
 * one with an earlier version. */

import { useEffect, useMemo, useState, useTransition } from 'react';
import type { AgentOverviewResponse } from '@keelgate/shared/api';
import { usePathname, useRouter, useSearchParams } from 'next/navigation';
import {
  Button,
  Callout,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Icon,
  Stack,
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
  EmptyState,
  Text,
} from '@keelgate/hades';
import Link from 'next/link';
import {
  AGENT_AVATAR_STATE,
  AgentAvatar,
  PageHeader,
  PermissionHint,
  StatusBadge,
  useIsWide,
  brandIcon,
} from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { plural } from '@keelgate/utils';
import { EFFORT_LABELS } from '@keelgate/shared/reasoning-effort';
import { useAgentDetailContext } from '../_context/agent-detail-context';
import { AgentOverviewTab } from './agent-overview-tab';
import { useAgentOverview } from '../_hooks/use-agent-overview';
import { DEFAULT_PERIOD } from '../../_lib/spend';
import type { Period } from '../../_lib/spend';
import { AgentRunsTab } from './agent-runs-tab';
import { AgentConfigureModal } from './agent-configure-modal';
import { AgentTriggersTab } from './agent-triggers-tab';
import { useHasScope, useTenantLocked } from '../../../_components/permissions-provider';
import { useWaitingProposals } from '../../../_components/waiting-proposals';
import { AgentGradesTab } from './agent-grades';
import { AgentVersionsTab } from './agent-versions';
import { AgentEvalsTab, type EvalsView } from './agent-evals';
import { MemoryList } from '../../../memory/_components/memory-list';
import { fetchAgentDetail } from '../_services/agent-detail-api';
import { gradeFilterOf } from '../../_lib/grades';
import { AGENT_STATE_LABEL, AGENT_STATE_STATUS } from '../../_types';
import { canMove, canStartRun } from '../../_components/agent-actions';
import { MoveAgentDialog } from '../../_components/move-agent-dialog';
import { OriginBadge } from '../../../factories/_components/factory-badge';
import { useFactoryOfAgents } from '../../../factories/_hooks/use-factories';
import { mayIn } from '../../../factories/_lib/factory-words';
import { useProposalFactory } from '../../../factories/_hooks/use-proposal-factory';

/** The tab, the open Grader and the runs' grade filter a URL names. Triggers needs `triggers:read`. */
function viewOf(params: URLSearchParams, canReadTriggers: boolean) {
  const named = params.get('tab') ?? '';
  const tabs = [
    'overview',
    'runs',
    'grades',
    ...(canReadTriggers ? ['triggers'] : []),
    'versions',
    'evals',
    'memory',
  ];
  const tab = tabs.includes(named) ? named : 'overview';
  return {
    tab,
    grader: tab === 'grades' ? (params.get('grader') ?? undefined) : undefined,
    gradeFilter: tab === 'runs' ? gradeFilterOf(params) : null,
    evals: {
      trial: tab === 'evals' ? (params.get('trial') ?? undefined) : undefined,
      compare: tab === 'evals' ? (params.get('compare') ?? undefined) : undefined,
    },
  };
}

interface AgentDetailPageProps {
  /** The default window's overview, fetched by the server render so first paint has data. */
  initialOverview?: AgentOverviewResponse | null | undefined;
}

export function AgentDetailPage({ initialOverview }: AgentDetailPageProps) {
  const { agent, status, error, stateCounts, setGradeFilter, applyAgent } = useAgentDetailContext();
  const router = useRouter();
  // Without an agent there is nothing to reload here: the server reads the page again.
  const [retrying, startRetry] = useTransition();
  // On a phone the primary action takes the width the secondary one leaves.
  const wide = useIsWide();
  const pathname = usePathname();
  const search = useSearchParams()?.toString() ?? '';

  const startRun = () => agent && router.push(APP_ROUTES.chatWith(agent.slug));
  const canReadTriggers = useHasScope(`triggers:agents:${agent?.slug ?? ''}:read`);
  const [moving, setMoving] = useState(false);
  const [moves, setMoves] = useState(0);
  const factoryOf = useFactoryOfAgents(agent !== null, moves);
  const home = agent ? factoryOf.get(agent.id) : undefined;
  const locked = useTenantLocked();
  const toDecide = useWaitingProposals().data?.owners.find(
    (o) => o.agent_type_id === agent?.id && o.can_decide,
  )?.waiting;
  const proposeIn = useProposalFactory(
    'agents',
    agent?.declared ? agent.id : null,
    agent?.identityMode === 'delegated' ? 'agents:delegated:write' : 'agents:autonomous:write',
  );
  // The URL holds the tab, the open Grader and the runs' grade filter.
  const { tab, grader, gradeFilter, evals } = useMemo(
    () => viewOf(new URLSearchParams(search), canReadTriggers),
    [search, canReadTriggers],
  );
  // The hook skips a grade filter equal to the one it holds, so the same URL is not reloaded.
  useEffect(() => {
    setGradeFilter(gradeFilter);
  }, [gradeFilter, setGradeFilter]);
  // The history API changes only the query, which Next syncs into useSearchParams without a server
  // request. Opening or leaving a Grader adds a history entry, so Back returns to where the reader was.
  const show = (next: string, nextGrader?: string) => {
    const query = new URLSearchParams({ tab: next });
    if (nextGrader) query.set('grader', nextGrader);
    const href = `${pathname}?${query}`;
    if (next === 'grades' && nextGrader !== grader) window.history.pushState(null, '', href);
    else window.history.replaceState(null, '', href);
  };
  const setTab = (next: string) => show(next);
  // A comparison and the form for one are places to come back from too.
  const showEvals = (view: EvalsView) => {
    const query = new URLSearchParams({ tab: 'evals' });
    if (view.trial) query.set('trial', view.trial);
    if (view.compare) query.set('compare', view.compare);
    window.history.pushState(null, '', `${pathname}?${query}`);
  };
  // The Configure modal, and the rail step it opens on.
  const [configureOpen, setConfigureOpen] = useState(false);
  const [configureSection, setConfigureSection] = useState<string | undefined>();
  const [period, setPeriod] = useState<Period>(DEFAULT_PERIOD);
  const { overview, status: overviewStatus } = useAgentOverview(
    agent?.slug,
    period,
    initialOverview,
  );

  // ── Not found ──────────────────────────────────────────────────────────────

  const back = (
    <Button variant="outline" asChild>
      <Link href={APP_ROUTES.agents.list}>Back to agents</Link>
    </Button>
  );

  if (status === 'not_found') {
    return (
      <EmptyState
        page
        icon="search-x"
        title="Agent not found"
        description="It may have been deleted, or you may not have access."
        action={back}
      />
    );
  }

  // ── Error fallback ─────────────────────────────────────────────────────────

  if (status === 'error' && !agent) {
    return (
      <Stack role="alert">
        <EmptyState
          page
          icon="triangle-alert"
          title="Agent did not load"
          description={error ?? 'Something went wrong.'}
          action={
            <Stack direction="horizontal" gap="snug" wrap justify="center">
              <Button disabled={retrying} onClick={() => startRetry(() => router.refresh())}>
                Try again
              </Button>
              {back}
            </Stack>
          }
        />
      </Stack>
    );
  }

  if (!agent) return null;

  const openConfigure = (section?: string) => {
    setConfigureSection(section);
    setConfigureOpen(true);
  };

  // A restored version changes what the header and the Configure modal show.
  const readAgain = async (id: string) => {
    const { agentType } = await fetchAgentDetail(id);
    if (agentType) applyAgent(agentType);
  };

  return (
    <Stack gap="comfortable">
      {/* Provisioning banner */}
      {agent.state === 'provisioning' && (
        <Callout variant="info">
          Agent is being provisioned, this usually takes 30–60 seconds.
        </Callout>
      )}

      <PageHeader
        title={agent.name}
        leading={
          <AgentAvatar
            slug={agent.slug}
            size={40}
            state={stateCounts?.by_state.active ? 'working' : AGENT_AVATAR_STATE[agent.state]}
            live
          />
        }
        status={
          <Stack direction="horizontal" align="center" gap="snug" wrap>
            <StatusBadge
              status={AGENT_STATE_STATUS[agent.state] ?? 'unknown'}
              label={AGENT_STATE_LABEL[agent.state]}
            />
            {(agent.declared || home) && (
              <OriginBadge factory={home} repository={agent.repository} />
            )}
          </Stack>
        }
        facts={[
          { label: 'Slug', value: agent.slug, mono: true, copy: agent.slug },
          { label: 'Model', value: agent.modelId, mono: true },
          ...(agent.reasoningEffort
            ? [{ label: 'Effort', value: `${EFFORT_LABELS[agent.reasoningEffort]} effort` }]
            : []),
          { label: 'Runtime', value: agent.framework, icon: brandIcon(agent.frameworkKey) },
          {
            label: 'Identity',
            value: agent.identityMode === 'delegated' ? 'Delegated' : 'Autonomous',
          },
        ]}
        primaryAction={
          <PermissionHint allowed={agent.canRun} action="start runs of this agent">
            <Button
              fullWidth={!wide}
              onClick={startRun}
              disabled={!canStartRun(agent)}
              {...(agent.canRun &&
                agent.state !== 'active' && { title: 'This agent is not ready' })}
            >
              <Icon name="play" size="xs" />
              Start run
            </Button>
          </PermissionHint>
        }
        actions={
          <>
            <Button variant="secondary" onClick={() => openConfigure()}>
              <Icon name="sliders-horizontal" size="xs" />
              Configure
            </Button>
            {canMove(agent) && !locked && (
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <Button variant="ghost" size="icon" aria-label={`More actions for ${agent.name}`}>
                    <Icon name="more-horizontal" size="xs" label="" />
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end">
                  <DropdownMenuItem onSelect={() => setMoving(true)}>
                    Move to a factory
                  </DropdownMenuItem>
                </DropdownMenuContent>
              </DropdownMenu>
            )}
          </>
        }
      />

      {/* Tabs */}
      <Tabs value={tab} onValueChange={setTab}>
        <TabsList>
          <TabsTrigger value="overview">Overview</TabsTrigger>
          <TabsTrigger value="runs">Runs</TabsTrigger>
          <TabsTrigger value="grades">Grades</TabsTrigger>
          {canReadTriggers && <TabsTrigger value="triggers">Triggers</TabsTrigger>}
          <TabsTrigger value="versions">Versions</TabsTrigger>
          <TabsTrigger value="evals">Evals</TabsTrigger>
          <TabsTrigger value="memory">
            Memory{' '}
            {toDecide !== undefined && (
              <Text
                as="span"
                size="supporting"
                color="subtle"
                tabular
                aria-label={`${plural(toDecide, 'proposal waits', 'proposals wait')} for a decision`}
                style={{ marginLeft: 2, lineHeight: 'inherit' }}
              >
                {toDecide}
              </Text>
            )}
          </TabsTrigger>
        </TabsList>
        <TabsContent value="overview">
          <AgentOverviewTab
            overview={overview}
            status={overviewStatus}
            period={period}
            onPeriodChange={setPeriod}
            canPropose={proposeIn !== null}
            onEditInstructions={() => openConfigure('behaviour')}
            onAddAccess={() => openConfigure('tools')}
            onViewAllRuns={() => setTab('runs')}
            onStartRun={startRun}
          />
        </TabsContent>
        <TabsContent value="runs">
          <AgentRunsTab onStartRun={startRun} />
        </TabsContent>
        {canReadTriggers && (
          <TabsContent value="triggers">
            <AgentTriggersTab mayCreate={home !== undefined && mayIn(home, 'triggers:write')} />
          </TabsContent>
        )}
        <TabsContent value="grades">
          <AgentGradesTab
            agentTypeId={agent.id}
            slug={agent.slug}
            grader={grader}
            onGrader={(name) => show('grades', name)}
          />
        </TabsContent>
        <TabsContent value="versions">
          <AgentVersionsTab
            agent={agent}
            onRestored={() => void readAgain(agent.id)}
            onEvals={showEvals}
          />
        </TabsContent>
        <TabsContent value="evals">
          <AgentEvalsTab
            agentTypeId={agent.id}
            slug={agent.slug}
            view={evals}
            onView={showEvals}
            onApplied={() => void readAgain(agent.id)}
          />
        </TabsContent>
        <TabsContent value="memory">
          <MemoryList
            owner={{ agent_type_id: agent.id }}
            noun="this agent"
            permission="permission to change this agent"
          />
        </TabsContent>
      </Tabs>

      {moving && (
        <MoveAgentDialog
          agent={agent}
          onClose={() => setMoving(false)}
          onMoved={() => {
            setMoving(false);
            setMoves((n) => n + 1);
          }}
        />
      )}

      <AgentConfigureModal
        open={configureOpen}
        initialSection={configureSection}
        proposeIn={proposeIn}
        onClose={() => setConfigureOpen(false)}
      />
    </Stack>
  );
}
