'use client';

/** @tier 3 — triggers-scoped. Shared Target step: route every delivery to one
 * agent, or let keelgate pick the agent and the run for each delivery. How runs
 * queue belongs with the rest of the queue, on Delivery. */

import { useState } from 'react';
import {
  Anchor,
  Button,
  Callout,
  Card,
  CardContent,
  Checkbox,
  DataTable,
  FormField,
  Grid,
  Icon,
  Input,
  NativeSelect,
  RadioCard,
  RadioGroup,
  RadioGroupItem,
  SectionLabel,
  Stack,
  StatusDot,
  Text,
  ToggleRow,
} from '@keelgate/hades';
import type { DataTableColumn, IconName } from '@keelgate/hades';
import { useBrand } from '@keelgate/theme/brand-provider';
import type { TriggerRoutingConfidence } from '@keelgate/shared/api';
import {
  inAnotherFactory,
  joinable,
  needsDescription,
  noRouterModels,
  routerModels,
  routingRowOf,
  SEVERAL_AGENTS,
} from './wizard-state';
import { MessageFields } from '../message-target';
import { RouteFlow } from '../route-flow';
import { TryRouter } from '../try-router';
import { ACCEPTED_LEVELS } from '../routing-words';
import { toRoutingRequest } from '../../_types';
import { APP_ROUTES } from '@keelgate/lib/routing';
import NextLink from 'next/link';
import type {
  DecisionModel,
  RoutingAgent,
  RoutingDraft,
  RoutingMode,
  RoutingOptions,
  StepComponentProps,
  TargetDraft,
  TriggerKindDefinition,
  TriggerWizardAgent,
  UnsureAction,
} from './types';
import { NEW_SOURCE } from './types';
import { AgentAvatar, OptionRow, permissionHintText } from '@keelgate/components';

function agentLabel(agent: TriggerWizardAgent): string {
  return agent.name?.trim() || agent.slug;
}

/** Above this many agents the list gains a search box and pages. */
const AGENT_SEARCH_THRESHOLD = 6;

/** Agents shown per page: enough to scan, few enough to never scroll. */
const AGENT_PAGE_SIZE = 5;

function confidenceOptions(mode: RoutingMode): {
  id: TriggerRoutingConfidence;
  title: string;
  description: string;
}[] {
  const description = (preset: TriggerRoutingConfidence, probability: number) =>
    mode === 'chat'
      ? `Acts on ${preset === 'loose' ? 'any answer' : `${ACCEPTED_LEVELS[preset]} confidence`}.`
      : `Acts at ${probability}% or more.`;
  return [
    { id: 'strict', title: 'Strict', description: description('strict', 85) },
    { id: 'balanced', title: 'Balanced (default)', description: description('balanced', 70) },
    { id: 'loose', title: 'Loose', description: description('loose', 50) },
  ];
}

const TARGETS: { mode: RoutingMode; icon: IconName; title: string; description: string }[] = [
  {
    mode: 'one',
    icon: 'bot',
    title: 'One agent',
    description: 'Every event starts a run of the agent you pick.',
  },
  {
    mode: 'decision',
    icon: 'route',
    title: 'A decision model chooses',
    description: 'Fast, with a real probability. Needs a decision provider.',
  },
  {
    mode: 'chat',
    icon: 'sparkles',
    title: 'A language model chooses',
    description: 'No extra provider. Costs more and only estimates how sure it is.',
  },
];

export function StepTarget({ state, patch, context, definition }: StepComponentProps) {
  if (state.sendsMessage)
    return <MessageFields value={state.message} onChange={(message) => patch({ message })} />;
  return (
    <TargetFields
      value={state}
      onChange={patch}
      agents={context.agents}
      agentsError={context.agentsError}
      options={context.routing}
      definition={definition}
      eventType={state.eventType}
      promptTemplate={state.promptTemplate}
      {...(state.sourceChoice !== '' &&
        state.sourceChoice !== NEW_SOURCE &&
        definition.apiKind === 'webhook' && { sourceId: state.sourceChoice })}
    />
  );
}

export interface TargetFieldsProps {
  value: TargetDraft;
  onChange: (next: Partial<TargetDraft>) => void;
  agents: TriggerWizardAgent[];
  agentsError?: string | null;
  /** Absent where only one agent can be the target. */
  options?: RoutingOptions;
  definition: TriggerKindDefinition;
  eventType: string;
  promptTemplate: string;
  /** What "Try it" offers recent deliveries of: a stored trigger, or a source before one exists. */
  triggerId?: string;
  sourceId?: string;
}

/** The target of a trigger, shared by the wizard and a stored trigger's Configuration tab. */
export function TargetFields({
  value,
  onChange,
  agents,
  agentsError,
  options,
  definition,
  eventType,
  promptTemplate,
  triggerId,
  sourceId,
}: TargetFieldsProps) {
  const picker = (
    <AgentPicker
      agents={agents}
      agentsError={agentsError}
      agentTypeId={value.agentTypeId}
      onPick={(agentTypeId) => onChange({ agentTypeId })}
    />
  );
  if (options === undefined) return picker;
  const routing = value.routing;
  const onRouting = (next: Partial<RoutingDraft>) => onChange({ routing: { ...routing, ...next } });
  // A model of one kind is not a model of the other.
  const choose = (mode: RoutingMode) => {
    if (mode === routing.mode) return;
    // The agent picked so far is the first candidate, and takes what the model is unsure about.
    const first = routing.mode === 'one' && routing.candidateIds.length === 0 && value.agentTypeId;
    onRouting({
      mode,
      modelId: '',
      ...(first && { candidateIds: [first], fallbackId: first }),
    });
  };
  const candidates =
    options.candidates.status === 'ready'
      ? options.candidates.items.filter((a) => routing.candidateIds.includes(a.id))
      : [];
  const picked = agents.filter((a) => a.id === value.agentTypeId);
  return (
    <Stack gap="relaxed">
      <RadioGroup
        value={routing.mode}
        onValueChange={(v) => choose(v as RoutingMode)}
        aria-label="How events reach an agent"
      >
        <Grid cols={{ base: 1, md: 3 }} gap="cozy">
          {TARGETS.map((t) => (
            <RadioCard
              key={t.mode}
              value={t.mode}
              selected={routing.mode === t.mode}
              onSelect={() => choose(t.mode)}
              icon={t.icon}
              title={t.title}
              description={t.description}
            />
          ))}
        </Grid>
      </RadioGroup>
      <Card inset>
        <CardContent padded compact>
          <RouteFlow
            event={definition.title}
            eventIcon={definition.icon}
            router={routing.mode === 'one' ? null : { kind: routing.mode, model: routing.modelId }}
            agents={routing.mode === 'one' ? picked : candidates}
            multiple={routing.multiple}
          />
        </CardContent>
      </Card>
      {routing.mode === 'one' ? (
        picker
      ) : (
        <ChooseSettings
          routing={routing}
          onRouting={onRouting}
          options={options}
          joins={joinable(definition)}
          onMultiple={(multiple) =>
            onChange({
              routing: { ...routing, multiple },
              ...(multiple &&
                value.maxParallel < SEVERAL_AGENTS && { maxParallel: SEVERAL_AGENTS }),
            })
          }
          joinKeyExample={definition.coalesceKeyExample?.(eventType)}
        />
      )}
      {routing.mode !== 'one' && routing.modelId !== '' && candidates.length > 0 && (
        <TryRouter
          kind={definition.apiKind}
          promptTemplate={promptTemplate}
          routing={toRoutingRequest(routingRowOf(routing, joinable(definition)))}
          agents={candidates}
          triggerId={triggerId}
          sourceId={sourceId}
        />
      )}
    </Stack>
  );
}

/** Route to one agent: the agent every delivery starts a run of. */
function AgentPicker({
  agents,
  agentsError,
  agentTypeId,
  onPick,
}: {
  agents: TriggerWizardAgent[];
  agentsError?: string | null;
  agentTypeId: string;
  onPick: (agentTypeId: string) => void;
}) {
  const [agentQuery, setAgentQuery] = useState('');
  const [agentPage, setAgentPage] = useState(0);
  const query = agentQuery.trim().toLowerCase();
  const matchingAgents =
    query === ''
      ? agents
      : agents.filter(
          (a) =>
            a.slug.toLowerCase().includes(query) || (a.name ?? '').toLowerCase().includes(query),
        );
  // Paged, never scrolled: a scroll region inside the step's own scroll was
  // two nested scrollbars, and flexbox clipping besides.
  const pageCount = Math.max(1, Math.ceil(matchingAgents.length / AGENT_PAGE_SIZE));
  const page = Math.min(agentPage, pageCount - 1);
  const visibleAgents = matchingAgents.slice(
    page * AGENT_PAGE_SIZE,
    page * AGENT_PAGE_SIZE + AGENT_PAGE_SIZE,
  );
  return (
    <Stack gap="relaxed">
      <Stack gap="cozy">
        <SectionLabel>Agent to run</SectionLabel>
        {agents.length === 0 && (
          <Callout variant="warning">
            {agentsError ?? 'No agents are available to bind. Create an autonomous agent first.'}
          </Callout>
        )}
        {agents.length > AGENT_SEARCH_THRESHOLD && (
          <AgentSearch
            query={agentQuery}
            onQuery={(q) => {
              setAgentQuery(q);
              setAgentPage(0);
            }}
            matching={matchingAgents.length}
            total={agents.length}
          />
        )}
        <RadioGroup value={agentTypeId} onValueChange={onPick} aria-label="Agent">
          <Stack gap="snug">
            {visibleAgents.length === 0 && (
              <Text size="caption" color="subtle">
                No agents match this search.
              </Text>
            )}
            {visibleAgents.map((a) => {
              const delegated = a.identityMode === 'delegated';
              const unrunnable = a.canRun === false;
              const blocked = delegated || unrunnable;
              return (
                <OptionRow
                  key={a.id}
                  control={
                    <Stack direction="horizontal" align="center" gap="cozy">
                      <RadioGroupItem value={a.id} aria-label={agentLabel(a)} disabled={blocked} />
                      <AgentAvatar slug={a.slug} size={32} />
                    </Stack>
                  }
                  title={agentLabel(a)}
                  detail={
                    <Text as="span" size="caption" mono color="muted">
                      {a.slug}
                    </Text>
                  }
                  selected={agentTypeId === a.id}
                  disabled={blocked}
                  onSelect={() => onPick(a.id)}
                  unavailable={
                    delegated
                      ? 'Delegated, started by people'
                      : unrunnable
                        ? permissionHintText('run this agent')
                        : undefined
                  }
                />
              );
            })}
          </Stack>
        </RadioGroup>
        <Pager
          page={page}
          pageCount={pageCount}
          shown={visibleAgents.length}
          total={matchingAgents.length}
          onPage={setAgentPage}
        />
      </Stack>
    </Stack>
  );
}

function AgentSearch({
  query,
  onQuery,
  matching,
  total,
}: {
  query: string;
  onQuery: (next: string) => void;
  matching: number;
  total: number;
}) {
  return (
    <Stack direction="horizontal" align="center" gap="cozy">
      <Stack grow maxWidth="search-field">
        <Input
          compact
          value={query}
          onChange={(e) => onQuery(e.target.value)}
          placeholder="Search agents…"
          aria-label="Search agents"
        />
      </Stack>
      <Text as="span" size="caption" color="subtle">
        {matching} of {total}
      </Text>
    </Stack>
  );
}

function Pager({
  page,
  pageCount,
  shown,
  total,
  onPage,
}: {
  page: number;
  pageCount: number;
  shown: number;
  total: number;
  onPage: (next: number) => void;
}) {
  if (pageCount <= 1) return null;
  return (
    <Stack direction="horizontal" align="center" justify="end" gap="snug">
      <Text as="span" size="caption" color="subtle">
        {page * AGENT_PAGE_SIZE + 1}–{page * AGENT_PAGE_SIZE + shown} of {total}
      </Text>
      <Button
        variant="ghost"
        size="icon"
        disabled={page === 0}
        aria-label="Previous agents"
        onClick={() => onPage(page - 1)}
      >
        <Icon name="chevron-left" size="2xs" />
      </Button>
      <Button
        variant="ghost"
        size="icon"
        disabled={page >= pageCount - 1}
        aria-label="More agents"
        onClick={() => onPage(page + 1)}
      >
        <Icon name="chevron-right" size="2xs" />
      </Button>
    </Stack>
  );
}

interface ChooseProps {
  routing: RoutingDraft;
  onRouting: (next: Partial<RoutingDraft>) => void;
  options: RoutingOptions;
}

function ChooseSettings({
  routing,
  onRouting,
  options,
  joins,
  onMultiple,
  joinKeyExample = '{{ repository.full_name }}#{{ issue.number }}',
}: ChooseProps & {
  /** The kind has a subject, so an event can join an open run. */
  joins: boolean;
  onMultiple: (multiple: boolean) => void;
  joinKeyExample?: string;
}) {
  const { productName } = useBrand();
  // With no model of this kind the target cannot work, so nothing else is offered.
  if (noRouterModels(routing.mode, options)) {
    return <NoRouterModel mode={routing.mode} />;
  }
  const agents = options.candidates.status === 'ready' ? options.candidates.items : [];
  const candidates = agents.filter((a) => routing.candidateIds.includes(a.id));
  return (
    <Stack gap="relaxed">
      <ModelPicker routing={routing} onRouting={onRouting} options={options} />
      <CandidatePicker routing={routing} onRouting={onRouting} options={options} />
      <ToggleRow
        label="May start more than one agent"
        description="One event starts a run of each agent that fits, at most 3. These runs are new: they join no open run."
        checked={routing.multiple}
        onChange={onMultiple}
      />

      <Stack gap="snug">
        <SectionLabel>Confidence</SectionLabel>
        <Text size="caption" color="subtle">
          How sure the model must be before an event is routed.
        </Text>
        <RadioGroup
          value={routing.confidence}
          onValueChange={(v) => onRouting({ confidence: v as TriggerRoutingConfidence })}
          aria-label="Confidence"
        >
          <Grid cols={{ base: 1, sm: 2, md: 3 }} gap="cozy">
            {confidenceOptions(routing.mode).map((o) => (
              <RadioCard
                key={o.id}
                value={o.id}
                selected={routing.confidence === o.id}
                onSelect={() => onRouting({ confidence: o.id })}
                title={o.title}
                description={o.description}
              />
            ))}
          </Grid>
        </RadioGroup>
      </Stack>

      <Stack gap="cozy">
        <SectionLabel>When {productName} is unsure</SectionLabel>
        <RadioGroup
          value={routing.unsure}
          onValueChange={(v) => onRouting({ unsure: v as UnsureAction })}
          aria-label={`When ${productName} is unsure`}
        >
          <Grid cols={{ base: 1, sm: 2, md: 3 }} gap="cozy">
            <RadioCard
              value="fallback"
              selected={routing.unsure === 'fallback'}
              onSelect={() => onRouting({ unsure: 'fallback' })}
              icon="user-check"
              title="Send to a fallback agent"
              description={`One of the candidates takes every delivery ${productName} is unsure about.`}
            />
            <RadioCard
              value="none"
              selected={routing.unsure === 'none'}
              onSelect={() => onRouting({ unsure: 'none' })}
              icon="x-circle"
              title="Don't start a run"
              description={`The delivery is recorded with ${productName}’s scores and nothing runs.`}
            />
            <RadioCard
              value="ask"
              selected={false}
              onSelect={() => undefined}
              icon="send"
              title="Ask in the conversation"
              description="Coming later."
              disabled
            />
          </Grid>
        </RadioGroup>
        {routing.unsure === 'fallback' && (
          <FormField
            label="Fallback agent"
            id="routing-fallback"
            hint={
              candidates.length === 0
                ? 'Pick candidate agents first.'
                : 'Limited to the candidate agents above.'
            }
          >
            <NativeSelect
              id="routing-fallback"
              value={routing.fallbackId}
              disabled={candidates.length === 0}
              onChange={(e) => onRouting({ fallbackId: e.target.value })}
            >
              <option value="">Choose an agent</option>
              {candidates.map((a) => (
                <option key={a.id} value={a.id}>
                  {agentLabel(a)}
                </option>
              ))}
            </NativeSelect>
          </FormField>
        )}
      </Stack>

      {joins && !routing.multiple && (
        <Stack gap="cozy">
          <ToggleRow
            label="Join open runs"
            description={`${productName} may send a delivery to an open run of a candidate agent started by a trigger. Runs people started are never joined.`}
            checked={routing.joinOpenRuns}
            onChange={(next) => onRouting({ joinOpenRuns: next })}
          />
          {routing.joinOpenRuns && (
            <Card inset>
              <CardContent padded compact>
                <FormField
                  label="Join key"
                  id="routing-join-key"
                  hint={`Optional. Template, same syntax as the prompt. A delivery whose key matches an open run of this trigger joins it without asking ${productName}.`}
                >
                  <Input
                    id="routing-join-key"
                    mono
                    value={routing.joinKey}
                    onChange={(e) => onRouting({ joinKey: e.target.value })}
                    placeholder={joinKeyExample}
                  />
                </FormField>
              </CardContent>
            </Card>
          )}
        </Stack>
      )}

      <Callout variant="info">
        <Stack direction="horizontal" gap="cozy" align="center">
          <Icon name="file-text" size="sm" color="accent" label="" shrink />
          <Text size="caption" color="muted">
            The trigger keeps one prompt. Whichever agent {productName} picks receives the same
            prompt.
          </Text>
        </Stack>
      </Callout>
    </Stack>
  );
}

/** Says what is missing and leads to where it is added. */
function NoRouterModel({ mode }: { mode: RoutingMode }) {
  const noun = mode === 'chat' ? 'chat model' : 'decision model';
  return (
    <Callout variant="warning">
      <Stack gap="snug" align="start">
        <Text size="caption" weight="emphasis">
          No {noun} is offered to you yet.
        </Text>
        <Text size="caption" color="muted">
          {mode === 'chat'
            ? 'Offer a chat model in the model catalog, or ask an administrator to let you use one.'
            : 'Add a provider that serves decisions and offer one of its models, or ask an administrator to let you use one.'}
        </Text>
        <Anchor asChild size="sm">
          <NextLink href={`${APP_ROUTES.modelGateway.catalog}?tab=providers`}>
            {mode === 'chat' ? 'Open the providers' : 'Add a decision provider'}
          </NextLink>
        </Anchor>
      </Stack>
    </Callout>
  );
}

function CandidatePicker({ routing, onRouting, options }: ChooseProps) {
  const { productName } = useBrand();
  const [query, setQuery] = useState('');
  const [page, setPage] = useState(0);
  const list = options.candidates;
  const agents = list.status === 'ready' ? list.items : [];
  const chosen = agents.filter((a) => routing.candidateIds.includes(a.id));
  const q = query.trim().toLowerCase();
  const matching =
    q === ''
      ? agents
      : agents.filter(
          (a) => a.slug.toLowerCase().includes(q) || (a.name ?? '').toLowerCase().includes(q),
        );
  const pageCount = Math.max(1, Math.ceil(matching.length / AGENT_PAGE_SIZE));
  const current = Math.min(page, pageCount - 1);
  const visible = matching.slice(current * AGENT_PAGE_SIZE, (current + 1) * AGENT_PAGE_SIZE);

  const toggle = (id: string, on: boolean) => {
    // A stored candidate whose agent is gone has no row to untick, so any change drops it.
    const kept = routing.candidateIds.filter((c) => c !== id && agents.some((a) => a.id === c));
    const candidateIds = on ? [...kept, id] : kept;
    onRouting({
      candidateIds,
      fallbackId: candidateIds.includes(routing.fallbackId) ? routing.fallbackId : '',
    });
  };

  return (
    <Stack gap="cozy">
      <Stack direction="horizontal" align="center" justify="between">
        <SectionLabel>Candidate agents</SectionLabel>
        <Text as="span" size="caption" color="subtle">
          {routing.candidateIds.length} selected
        </Text>
      </Stack>
      <Text size="caption" color="subtle">
        {productName} routes on each agent’s description, so a clear description routes better. Only
        agents this trigger may run can be picked, and all of one factory.
      </Text>
      {list.status === 'loading' && (
        <Text size="caption" color="subtle">
          Loading agents…
        </Text>
      )}
      {list.status === 'error' && <Callout variant="error">{list.message}</Callout>}
      {list.status === 'ready' && agents.length === 0 && (
        <Callout variant="warning">
          No agents are available. Create an autonomous agent first.
        </Callout>
      )}
      {agents.length > AGENT_SEARCH_THRESHOLD && (
        <AgentSearch
          query={query}
          onQuery={(next) => {
            setQuery(next);
            setPage(0);
          }}
          matching={matching.length}
          total={agents.length}
        />
      )}
      <Stack gap="snug">
        {agents.length > 0 && visible.length === 0 && (
          <Text size="caption" color="subtle">
            No agents match this search.
          </Text>
        )}
        {visible.map((a) => (
          <CandidateCard
            key={a.id}
            agent={a}
            checked={routing.candidateIds.includes(a.id)}
            elsewhere={inAnotherFactory(a, chosen)}
            onToggle={(on) => toggle(a.id, on)}
          />
        ))}
      </Stack>
      <Pager
        page={current}
        pageCount={pageCount}
        shown={visible.length}
        total={matching.length}
        onPage={setPage}
      />
    </Stack>
  );
}

function CandidateCard({
  agent: a,
  checked,
  elsewhere,
  onToggle,
}: {
  agent: RoutingAgent;
  checked: boolean;
  /** It is in another factory than those chosen. */
  elsewhere: boolean;
  onToggle: (on: boolean) => void;
}) {
  const { productName } = useBrand();
  const enabled = a.runnable && !elsewhere;
  return (
    <OptionRow
      control={
        <Stack direction="horizontal" align="center" gap="cozy">
          <Checkbox
            checked={checked}
            onChange={onToggle}
            disabled={!enabled}
            aria-label={agentLabel(a)}
          />
          <AgentAvatar slug={a.slug} size={32} />
        </Stack>
      }
      title={agentLabel(a)}
      detail={
        <Stack gap="tight" minWidth="none">
          <Text as="span" size="caption" mono color="muted">
            {a.slug}
          </Text>
          {a.description.trim() !== '' && (
            <Text size="caption" color="muted">
              {a.description}
            </Text>
          )}
          {!enabled && (a.reason !== undefined || elsewhere) && (
            <Text size="caption" color="subtle">
              Cannot be picked:{' '}
              {a.runnable ? 'it is in another factory than those picked' : a.reason}.
            </Text>
          )}
          {enabled && needsDescription(a) && (
            <Stack direction="horizontal" align="center" gap="tight">
              <StatusDot status="degraded" size="sm" />
              <Text size="caption" color="muted">
                Add a description so {productName} can route to this agent.
              </Text>
            </Stack>
          )}
        </Stack>
      }
      selected={checked}
      disabled={!enabled}
      onSelect={() => onToggle(!checked)}
    />
  );
}

/** Columns for the decision model table, the paged radio-per-row list the environment wizard uses for images. */
const MODEL_COLUMNS: DataTableColumn<DecisionModel>[] = [
  {
    id: 'select',
    header: '',
    gridWidth: '24px',
    locked: true,
    cell: (m) => <RadioGroupItem value={m.id} aria-label={m.name} />,
  },
  {
    id: 'name',
    header: 'Name',
    gridWidth: 'minmax(0, 1fr)',
    wrap: true,
    locked: true,
    cell: (m) => (
      <Text as="span" size="supporting" weight="emphasis">
        {m.name}
      </Text>
    ),
  },
  {
    id: 'id',
    header: 'Model',
    gridWidth: 'minmax(0, 1.4fr)',
    wrap: true,
    locked: true,
    cell: (m) => (
      <Text as="span" size="micro" mono color="subtle">
        {m.id}
      </Text>
    ),
  },
];

function ModelPicker({ routing, onRouting, options }: ChooseProps) {
  const list = routerModels(routing.mode, options);
  const noun = routing.mode === 'chat' ? 'language model' : 'decision model';
  const title = routing.mode === 'chat' ? 'Language model' : 'Decision model';
  // The selected model always matches, so filtering never hides the current choice.
  const searchModels = (m: DecisionModel, query: string) =>
    m.id === routing.modelId ||
    [m.name, m.id].some((v) => v.toLowerCase().includes(query.toLowerCase()));
  return (
    <Stack gap="cozy">
      <SectionLabel>{title}</SectionLabel>
      <Text size="caption" color="subtle">
        {routing.mode === 'chat'
          ? 'It reads each event and the candidates’ descriptions, with no tools, and answers with an agent and a short reason.'
          : 'It reads each event and the candidates’ descriptions and gives each a probability.'}
      </Text>
      {list.status === 'loading' && (
        <Text size="caption" color="subtle">
          Loading {noun}s…
        </Text>
      )}
      {list.status === 'error' && <Callout variant="error">{list.message}</Callout>}
      {list.status === 'ready' && (
        <RadioGroup
          value={routing.modelId}
          onValueChange={(v) => onRouting({ modelId: v })}
          aria-label={title}
        >
          <DataTable
            data={list.items}
            columns={MODEL_COLUMNS}
            getRowKey={(m) => m.id}
            onRowClick={(m) => onRouting({ modelId: m.id })}
            rowLabel={(m) => `Use ${m.name}`}
            emptyMessage={`No ${noun}s are offered.`}
            filteredEmptyMessage={`No ${noun}s match.`}
            searchFn={searchModels}
            searchPlaceholder={`Search ${noun}s`}
            noun={`${noun}s`}
            pagination={{ pageSizeOptions: [5, 10, 20], defaultPageSize: 5 }}
          />
        </RadioGroup>
      )}
    </Stack>
  );
}
