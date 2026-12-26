'use client';

/**
 * @tier 3 — run-page-scoped. The run page's right rail: who started the run and took part, its links,
 * what it cost, its set-up as lines that open, and its grades.
 */

import { useState, type ReactNode } from 'react';
import Link from 'next/link';
import {
  Anchor,
  Avatar,
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Icon,
  Popover,
  PopoverContent,
  PopoverTrigger,
  Progress,
  Stack,
  Text,
  type IconColor,
  type IconName,
} from '@keelgate/hades';
import { isSafeUrl } from '@keelgate/lib/safe-url';
import { EFFORT_LABELS } from '@keelgate/shared/reasoning-effort';
import { agentNameFromPrincipalId } from '@keelgate/utils';
import { APP_ROUTES } from '@keelgate/lib/routing';
import {
  AgentAvatar,
  MarketplaceBadge,
  PROVIDER_NAME,
  sourceIcon,
  sourceKey,
  sourceOrigin,
} from '@keelgate/components';
import { plural as countOf } from '@keelgate/utils';
import {
  ENDED,
  harnessLabel,
  participantsOf,
  tokensLine,
  type Participant,
  type RunBundleView,
  type RunPluginView,
  type RunSkillView,
  type RunView,
} from '../_lib/run-view';
import { branchName, EDGE } from '../_lib/run-styles';
import type { ChainRun } from '../_lib/chain-runs';
import { CutText } from './cut-text';
import { PaneResize, usePaneWidth } from './pane-resize';
import { RunCatalog } from './run-plugins';
import { useRunContext } from '../_context/run-context';
import { useRunGrades } from '../_hooks/use-run-grades';
import { RailGrades } from './run-grades';
import { RailConfiguration } from './run-configuration';
import { RailMemories } from './run-memories';
import { SetupRow } from './setup-row';
import { SystemMark } from './trigger-event';
import { useRunsQuery } from '../_hooks/use-runs-query';

/** A part of the rail. One with nothing in it is left out by whoever draws it. */
function Part({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Stack gap="cozy" minWidth="none" role="region" aria-label={title}>
      <Text size="caption" color="subtle">
        {title}
      </Text>
      {children}
    </Stack>
  );
}

// ── People: everyone who started or steered the run ─────────────────────────

/** A participant's mark: a person's avatar, a plain figure for an account with no name, an agent's own avatar when its id names it, a bolt for a trigger. */
function Mark({ p }: { p: Participant }) {
  if (p.unnamed) return <SystemMark icon="user" size={24} />;
  if (p.kind === 'person') return <Avatar name={p.name} size="xs" />;
  const slug = p.kind === 'agent' && agentNameFromPrincipalId(p.id.replace(/^id:/, ''));
  if (slug) return <AgentAvatar slug={slug} size={24} />;
  return <SystemMark icon={p.kind === 'agent' ? 'bot' : 'zap'} size={24} />;
}

const plural = (n: number, one: string, many: string) => (n ? `${n} ${n === 1 ? one : many}` : '');

/** "from Slack", of a starter's "Started the run from Slack". */
const startedHow = (p: Participant) => (p.details[0] ?? '').replace(/^Started the run ?/, '');

/** Who started the run, with the marks of the others who took part. It opens to how each did. */
function PeopleStack({ run }: { run: RunView }) {
  const ps = participantsOf(run);
  if (!ps.length) return null;
  const starter = ps.find((p) => p.details[0]?.startsWith('Started'));
  const others = ps.filter((p) => p !== starter);
  const count = (k: Participant['kind']) => others.filter((p) => p.kind === k && !p.outside).length;
  // Outside accounts no person is linked to are counted by provider, never as people.
  const providers = [...new Set(others.flatMap((p) => (p.outside ? [p.outside] : [])))];
  const outside = providers.map((provider) =>
    plural(
      others.filter((p) => p.outside === provider).length,
      `${provider} account`,
      `${provider} accounts`,
    ),
  );
  const facts = [
    plural(count('person'), 'person', 'people'),
    ...outside,
    plural(count('agent'), 'agent', 'agents'),
    plural(count('trigger'), 'trigger', 'triggers'),
  ].filter(Boolean);
  // A trigger with no person behind it started the run through itself.
  const how = starter && starter.kind !== 'trigger' && startedHow(starter);
  return (
    <Part title={starter ? 'Started by' : 'People'}>
      <Popover>
        <PopoverTrigger asChild>
          <Button
            variant="ghost"
            size="sm"
            aria-label="Who took part"
            style={{ justifyContent: 'flex-start', paddingInline: 0, height: 'auto', minWidth: 0 }}
          >
            <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
              <Stack direction="horizontal" shrink>
                {ps.map((p, i) => (
                  <Stack
                    key={p.id}
                    style={{
                      marginLeft: i ? -6 : 0,
                      borderRadius: 999,
                      boxShadow: '0 0 0 2px var(--color-background)',
                    }}
                  >
                    <Mark p={p} />
                  </Stack>
                ))}
              </Stack>
              <Text as="span" size="supporting" align="start" truncate>
                {starter ? starter.name : facts.join(', ')}
                {how && (
                  <Text as="span" size="supporting" color="muted">
                    {' '}
                    {how}
                  </Text>
                )}
              </Text>
            </Stack>
          </Button>
        </PopoverTrigger>
        <PopoverContent align="start">
          <Stack gap="snug" padding="tight">
            {ps.map((p) => (
              <Stack key={p.id} direction="horizontal" align="center" gap="snug">
                <Mark p={p} />
                <Stack gap="none" minWidth="none">
                  <Text size="supporting">{p.name}</Text>
                  <Stack direction="horizontal" gap="snug" wrap>
                    {p.details.map((detail) => (
                      <Text key={detail} size="caption" color="subtle">
                        {detail}
                      </Text>
                    ))}
                  </Stack>
                </Stack>
              </Stack>
            ))}
          </Stack>
        </PopoverContent>
      </Popover>
      {starter && facts.length > 0 && (
        <Text size="caption" color="subtle" style={{ lineHeight: 1.4 }}>
          {facts.join(', ')} took part: {others.map((p) => p.name).join(', ')}
        </Text>
      )}
    </Part>
  );
}

// ── Links ────────────────────────────────────────────────────────────────────

function Links({ run, chain }: { run: RunView; chain: Map<string, ChainRun> }) {
  if (!run.sources.length) return null;
  return (
    <Part title="Links">
      {run.sources.map((src) => (
        <LinkRow key={sourceKey(src)} src={src} chain={chain} />
      ))}
    </Part>
  );
}

/**
 * A run of the chain as a link to its page, named by its agent. Its accessible name adds the start
 * time to tell apart two runs of one agent. It keeps the Runs page's filters.
 */
function ChainRunLink({ run }: { run: ChainRun }) {
  const runsQuery = useRunsQuery();
  return (
    <Anchor asChild size="inherit">
      <Link
        href={APP_ROUTES.agents.run(run.slug, run.id, runsQuery)}
        aria-label={`${run.label}, started ${run.meta}`}
      >
        {run.label}
      </Link>
    </Anchor>
  );
}

/**
 * One link with its origin. An inherited one names the agent of the run it came from when the
 * chain holds that run, and otherwise shows the run's full id.
 */
function LinkRow({
  src,
  chain,
}: {
  src: RunView['sources'][number];
  chain: Map<string, ChainRun>;
}) {
  const from = src.origin === 'inherited' && src.from_run ? chain.get(src.from_run) : undefined;
  // How the platform came by the link is for who asks. Only one from another run says so by itself.
  const origin = sourceOrigin(src, true);
  return (
    <Stack direction="horizontal" align="start" gap="snug">
      <Icon name={sourceIcon(src)} size="2xs" color="subtle" label="" />
      <Stack gap="none" minWidth="none">
        <Text size="supporting" truncate>
          {/* A source URL is recorded data; only an http(s) one becomes a link. */}
          {isSafeUrl(src.url) ? (
            <Anchor href={src.url} target="_blank" rel="noopener noreferrer" title={origin}>
              {branchName(src.label)}
            </Anchor>
          ) : (
            branchName(src.label)
          )}
        </Text>
        {from ? (
          <Text size="caption" color="subtle" truncate>
            Linked from <ChainRunLink run={from} />
          </Text>
        ) : (
          origin &&
          src.origin === 'inherited' && (
            <Text size="caption" color="subtle" truncate>
              {origin}
            </Text>
          )
        )}
      </Stack>
    </Stack>
  );
}

// ── Set-up ───────────────────────────────────────────────────────────────────

/** One fact of an opened line. */
function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <Stack direction="horizontal" align="baseline" justify="between" gap="cozy" minWidth="none">
      <Text size="caption" color="subtle" style={{ whiteSpace: 'nowrap' }}>
        {label}
      </Text>
      {children}
    </Stack>
  );
}

const FactText = ({ children }: { children: string }) => (
  <Text size="caption" align="end">
    {children}
  </Text>
);

function ModelRow({ run }: { run: RunView }) {
  if (!run.model) return null;
  const [provider, model] = run.model.includes('/')
    ? [run.model.slice(0, run.model.indexOf('/')), run.model.slice(run.model.indexOf('/') + 1)]
    : ['', run.model];
  return (
    <SetupRow label="Model" value={model}>
      <Stack gap="snug" minWidth="none">
        <Fact label="Name">
          <CutText text={run.model} />
        </Fact>
        {provider && (
          <Fact label="Provider">
            <FactText>{provider}</FactText>
          </Fact>
        )}
        <Fact label="Effort">
          <FactText>{run.effort ? EFFORT_LABELS[run.effort] : "The model's default"}</FactText>
        </Fact>
        {run.modelChosen && (
          <Text size="caption" color="subtle">
            Chosen for this run
          </Text>
        )}
      </Stack>
    </SetupRow>
  );
}

/** A long run of hex digits, such as a digest or a commit, says no more than its first seven. */
const shortId = (id: string) => (/^[0-9a-f]{12,}$/.test(id) ? id.slice(0, 7) : id);

/** An image as its own name and its version: the digest it is pinned to, or its tag. */
export function imageParts(image: string): { name: string; version: string } {
  const last = image.split('/').pop() ?? '';
  const [ref = '', digest] = last.split('@sha256:');
  const [name = '', tag = ''] = ref.split(':');
  return { name, version: shortId(digest ?? tag) };
}

function EnvironmentRow({ run }: { run: RunView }) {
  const sandbox = run.record?.sandbox;
  if (!sandbox) return null;
  const { name, version } = imageParts(sandbox.image);
  return (
    <SetupRow label="Environment" value={sandbox.environment}>
      <Stack gap="snug" minWidth="none">
        <Fact label="Image">
          <CutText text={name} full={sandbox.image} />
        </Fact>
        {version && (
          <Fact label="Version">
            <CutText text={version} full={sandbox.image} />
          </Fact>
        )}
      </Stack>
    </SetupRow>
  );
}

const connectionName = (connection: string) =>
  Object.hasOwn(PROVIDER_NAME, connection)
    ? PROVIDER_NAME[connection as keyof typeof PROVIDER_NAME]
    : connection;

/** What a connection lets the run read and change, what it can change first. */
function accessOf(actions: string[]): { resource: string; writes: boolean }[] {
  const by = new Map<string, boolean>();
  for (const action of actions) {
    const [resource = '', verb] = action.split(':');
    by.set(resource, by.get(resource) || verb === 'write');
  }
  return [...by]
    .map(([resource, writes]) => ({ resource, writes }))
    .sort((a, b) => Number(b.writes) - Number(a.writes));
}

function AccessRow({ run }: { run: RunView }) {
  const connectors = (run.record?.connectors ?? []).map((c) => ({
    name: connectionName(c.connection),
    icon: c.connection.includes('github') ? ('github' as const) : ('key' as const),
    access: accessOf(c.actions),
  }));
  const [only] = connectors;
  if (!only) return null;
  const writes = connectors.reduce((n, c) => n + c.access.filter((a) => a.writes).length, 0);
  const who = connectors.length === 1 ? only.name : `${connectors.length} connections`;
  return (
    <SetupRow label="Access" value={`${who}, ${writes ? `writes ${writes}` : 'read only'}`}>
      {connectors.map((c) => (
        <Stack key={c.name} gap="snug" minWidth="none">
          <Stack direction="horizontal" align="center" gap="snug">
            <LeadIcon name={c.icon} />
            <Text size="supporting" truncate>
              {c.name}
            </Text>
          </Stack>
          {c.access.map((a) => (
            <Fact key={a.resource} label={a.resource}>
              <Text size="caption" color={a.writes ? 'foreground' : 'subtle'}>
                {a.writes ? 'read, write' : 'read'}
              </Text>
            </Fact>
          ))}
        </Stack>
      ))}
    </SetupRow>
  );
}

/** An icon centred on the first line of the text beside it, whatever that text's size. */
function LeadIcon({
  name,
  color = 'subtle',
  label = '',
}: {
  name: IconName;
  color?: IconColor;
  label?: string;
}) {
  return (
    <Stack align="center" justify="center" shrink style={{ height: 20, width: 14 }}>
      <Icon name={name} size="2xs" color={color} label={label} />
    </Stack>
  );
}

// ── Skills: the bundles the run started with ────────────────────────────────

/** Distinct skills across bundles: a skill in two bundles reaches the run once. */
function skillCounts(bundles: RunBundleView[]) {
  const all = new Map(
    bundles.flatMap((b) => b.skills.map((s) => [`${s.marketplace}:${s.path}`, s] as const)),
  );
  const missing = [...all.values()].filter((s) => !s.commit).length;
  const used = [...all.values()].filter((s) => s.invocations).length;
  const tracked = [...all.values()].some((s) => typeof s.invocations === 'number');
  return { total: all.size, delivered: all.size - missing, used: tracked ? used : null };
}

/** The warning mark, in a box the width of the rail's lead icons so titles beside it align. */
function NotDeliveredMark() {
  return <LeadIcon name="triangle-alert" color="status-degraded" label="Not delivered" />;
}

/** Why a skill was not delivered, from the reason the run recorded. */
export function notDeliveredReason(s: RunSkillView): string {
  switch (s.reason) {
    case 'marketplace_unavailable':
      return `Not delivered: ${s.marketplace} unreachable`;
    case 'skill_unavailable':
      return "Not delivered: the skill's files could not be read";
    case 'too_large':
      return "Not delivered: the run's skills passed the size limit";
    case 'invalid_name':
      return 'Not delivered: invalid skill name';
    case 'invalid_path':
      return 'Not delivered: invalid file path in the skill';
    case 'duplicate_name':
      return 'Not delivered: another skill has the same name';
    default:
      return 'Not delivered';
  }
}

/** A skill: its name, then its Marketplace and commit, or why it was not delivered. */
function SkillRow({ s }: { s: RunSkillView }) {
  return (
    <Stack direction="horizontal" align="start" gap="snug">
      {s.commit ? <Stack shrink style={{ width: 14 }} /> : <NotDeliveredMark />}
      <Stack grow minWidth="none" gap="tight">
        <Stack direction="horizontal" align="center" justify="between" gap="snug">
          <Text size="supporting" truncate>
            {s.name}
          </Text>
          {s.commit && s.invocations !== undefined && (
            <Stack shrink={false}>
              <Text size="caption" color={s.invocations ? 'foreground' : 'muted'}>
                {s.invocations === null
                  ? 'Untracked'
                  : s.invocations === 0
                    ? 'No use recorded'
                    : countOf(s.invocations, 'invocation', 'invocations')}
              </Text>
            </Stack>
          )}
        </Stack>
        <Stack direction="horizontal" align="center" gap="cozy" minWidth="none">
          <Stack shrink={false}>
            <MarketplaceBadge name={s.marketplace} />
          </Stack>
          {s.commit && (
            <Text as="span" size="caption" color="subtle" mono>
              {s.commit.slice(0, 7)}
            </Text>
          )}
        </Stack>
        {!s.commit && (
          <Text size="caption" color="muted">
            {notDeliveredReason(s)}
          </Text>
        )}
      </Stack>
    </Stack>
  );
}

/** One bundle, collapsed unless a skill in it was not delivered. */
function BundleGroup({ b }: { b: RunBundleView }) {
  const { total, delivered } = skillCounts([b]);
  const [open, setOpen] = useState(delivered < total);
  return (
    <Collapsible open={open} onOpenChange={setOpen}>
      <CollapsibleTrigger asChild>
        <Button variant="ghost" size="tile" fullWidth>
          <Stack direction="horizontal" align="center" gap="snug" grow minWidth="none">
            <Stack shrink align="center" style={{ width: 14 }}>
              <Icon
                name="chevron-right"
                size="2xs"
                color="subtle"
                rotate={open ? 90 : 0}
                label=""
              />
            </Stack>
            <Stack grow minWidth="none">
              <Text as="span" size="supporting" align="start" truncate>
                {b.name}
              </Text>
            </Stack>
            {delivered < total && <NotDeliveredMark />}
            <Text as="span" size="caption" color="subtle" tabular>
              {delivered < total ? `${delivered} of ${total}` : total}
            </Text>
          </Stack>
        </Button>
      </CollapsibleTrigger>
      <CollapsibleContent>
        <Stack gap="cozy" paddingTop="cozy">
          {b.skills.map((s) => (
            <SkillRow key={`${s.marketplace}:${s.path}`} s={s} />
          ))}
        </Stack>
      </CollapsibleContent>
    </Collapsible>
  );
}

/** "57, used 3", "5 of 7" when some did not arrive, with the plugins after them. */
export function skillsWords(bundles: RunBundleView[], plugins: RunPluginView[]): string {
  const { total, delivered, used } = skillCounts([
    ...bundles,
    ...plugins.map((p) => ({ name: p.plugin.name, slug: p.plugin.name, skills: p.skills })),
  ]);
  return [
    (total > 0 || !plugins.length) && (delivered < total ? `${delivered} of ${total}` : `${total}`),
    used !== null && `used ${used}`,
    plugins.length > 0 && countOf(plugins.length, 'plugin', 'plugins'),
  ]
    .filter(Boolean)
    .join(', ');
}

function SkillsRow({ run }: { run: RunView }) {
  const bundles = run.record?.bundles ?? [];
  const plugins = run.record?.plugins ?? [];
  if (!bundles.length && !plugins.length) return null;
  const label = plugins.length ? 'Skills and plugins' : 'Skills';
  // The run started with no skills: its bundles are listed by name, with nothing to open.
  if (run.record?.skillsUnavailable)
    return (
      <SetupRow label={label} value="Not loaded" warning="Not delivered">
        <Text size="caption" color="muted" style={{ lineHeight: 1.4 }}>
          Skills could not be loaded for this run
        </Text>
        {bundles.map((b) => (
          <Text key={b.slug} size="supporting" truncate>
            {b.name}
          </Text>
        ))}
      </SetupRow>
    );
  const missing =
    [...bundles, ...plugins].some((v) => v.skills.some((s) => !s.commit)) ||
    plugins.some((v) => v.plugin.error);
  const groups = bundles.map((b) => <BundleGroup key={b.slug} b={b} />);
  return (
    <SetupRow
      label={label}
      value={skillsWords(bundles, plugins)}
      warning={missing ? 'Not all delivered' : undefined}
    >
      {plugins.length > 0 ? (
        <RunCatalog
          plugins={plugins}
          bundles={groups}
          renderSkill={(skill) => <SkillRow key={`${skill.marketplace}:${skill.path}`} s={skill} />}
        />
      ) : (
        groups
      )}
    </SetupRow>
  );
}

function SetUp({ run }: { run: RunView }) {
  return (
    <Part title="Set-up">
      <Stack gap="none" minWidth="none">
        <ModelRow run={run} />
        {run.harness && <SetupRow label="Harness" value={harnessLabel(run.harness)} />}
        <EnvironmentRow run={run} />
        <AccessRow run={run} />
        <SkillsRow run={run} />
        <RailMemories runId={run.id} slug={run.agent.slug} />
        <RailConfiguration runId={run.id} />
      </Stack>
    </Part>
  );
}

// ── Cost ─────────────────────────────────────────────────────────────────────

/** How much of the run's input the model read from its cache; null when it read nothing yet. */
function cachedShare(run: RunView): number | null {
  const r = run.record;
  const input = r ? r.inputTokens + r.cachedTokens : 0;
  return r && input > 0 ? Math.round((r.cacheReadTokens / input) * 100) : null;
}

function Cost({ run }: { run: RunView }) {
  const r = run.record;
  if (!r) return null;
  const { usd, limitUsd } = run.spend;
  const share = cachedShare(run);
  return (
    <Part title="Cost">
      <Stack direction="horizontal" align="baseline" gap="snug">
        <Text as="span" size="lead" weight="strong" tabular style={{ lineHeight: 1.2 }}>
          ${usd.toFixed(2)}
        </Text>
        {limitUsd && (
          <Text as="span" size="supporting" color="muted" tabular>
            of ${limitUsd.toFixed(2)}
          </Text>
        )}
      </Stack>
      {limitUsd && (
        <Progress
          label="Spent of the run's limit"
          value={usd}
          max={limitUsd}
          size="hairline"
          variant={usd >= limitUsd ? 'error' : 'default'}
        />
      )}
      <Stack gap="tight">
        <Text size="caption" color="muted" tabular style={{ lineHeight: 1.4 }}>
          {countOf(r.requests, 'model call', 'model calls')}
          {share !== null && `, ${share}% of the input from cache`}
        </Text>
        <Text size="caption" color="subtle" tabular style={{ lineHeight: 1.4 }}>
          {tokensLine(run)}
        </Text>
      </Stack>
    </Part>
  );
}

/** The run's grades, read once it has ended. */
export function Grades({ run }: { run: RunView }) {
  const ctx = useRunContext();
  const grades = useRunGrades(
    run.id,
    ctx.agentType?.id,
    ctx.runState === null ? null : ENDED.has(ctx.runState),
  );
  return <RailGrades grades={grades} />;
}

/**
 * The rail: who started the run, its links, cost, set-up and grades. Beside the run a person can drag its
 * edge; as a sheet it fills the panel it opens in.
 */
export function RunRail({
  run,
  sheet,
  chain = [],
}: {
  run: RunView;
  sheet?: boolean;
  /** The runs of the run's link chain, the open run included. */
  chain?: ChainRun[];
}) {
  const width = usePaneWidth('details');
  const byId = new Map(chain.map((r) => [r.id, r]));
  const column = (
    <Stack
      gap="loose"
      overflowY="auto"
      style={{
        // As high as what it holds, up to the page's height.
        flex: '1 1 auto',
        minHeight: 0,
        padding: sheet ? '8px 20px 28px' : '24px 22px',
        scrollbarWidth: 'none',
      }}
    >
      <PeopleStack run={run} />
      <Links run={run} chain={byId} />
      <Cost run={run} />
      <SetUp run={run} />
      <Grades run={run} />
    </Stack>
  );
  if (sheet) return column;
  return (
    <Stack gap="none" shrink position="relative" style={{ width, boxShadow: EDGE.left }}>
      {column}
      <PaneResize pane="details" />
    </Stack>
  );
}
