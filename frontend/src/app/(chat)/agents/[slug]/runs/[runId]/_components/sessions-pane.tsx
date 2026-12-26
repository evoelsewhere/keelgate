'use client';

/**
 * @tier 3 — run-page-scoped. The run and the agent's other runs, beside it. A run in a link chain
 * shows the chain as a timeline in the order its runs started, with its own in place.
 */

import { useState, type CSSProperties, type ReactNode } from 'react';
import Link from 'next/link';
import {
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Icon,
  Stack,
  StatusDot,
  Text,
  type IconName,
  type StatusDotProps,
} from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { RunState } from '../_types';
import type { EarlierRun } from '../_lib/to-run-view';
import type { ChainRuns } from '../_hooks/use-chain-runs';
import type { ChainRun } from '../_lib/chain-runs';
import { useRunsQuery } from '../_hooks/use-runs-query';
import { commandParts, formatMinutes, formatSpan, type RunView, type Step } from '../_lib/run-view';
import { EDGE, NOWRAP } from '../_lib/run-styles';
import { PaneResize, usePaneWidth } from './pane-resize';
import { RunMark } from './run-mark';

/** A run's title takes two lines in the narrow pane before it is cut. */
const TWO_LINES = {
  display: '-webkit-box',
  WebkitLineClamp: 2,
  WebkitBoxOrient: 'vertical',
  overflow: 'hidden',
  overflowWrap: 'anywhere',
} as const;

export function SessionRow({
  label,
  meta,
  href,
  active,
  running,
  waiting,
  failed,
  indent,
  icon,
}: {
  label: string;
  meta: string;
  href?: string;
  active?: boolean;
  running?: boolean;
  waiting?: boolean;
  failed?: boolean;
  indent?: boolean;
  /** Replaces the state mark, for a row that is an action rather than a run. */
  icon?: IconName;
}) {
  const row = (
    <Stack
      direction="horizontal"
      align="center"
      gap="snug"
      style={{
        padding: '7px 10px',
        paddingLeft: indent ? 28 : 10,
        borderRadius: 6,
        background: active ? 'var(--color-surface-elevated)' : 'transparent',
      }}
    >
      {icon ? (
        <Icon name={icon} size="2xs" color="subtle" label="" />
      ) : (
        <RunMark running={running} waiting={waiting} failed={failed} />
      )}
      <Text
        size="supporting"
        color={active ? 'foreground' : 'muted'}
        title={label}
        style={{ flex: 1, minWidth: 0, ...TWO_LINES }}
      >
        {label}
      </Text>
      <Text size="caption" color="subtle" style={NOWRAP}>
        {meta}
      </Text>
    </Stack>
  );
  return href ? (
    <Stack asChild>
      <Link href={href} style={{ textDecoration: 'none', color: 'inherit' }}>
        {row}
      </Link>
    </Stack>
  ) : (
    row
  );
}

/** The left pane's column: beside the run, where a person can drag its edge, or filling the drawer it opens in. */
export function PaneFrame({ drawer, children }: { drawer?: boolean; children: ReactNode }) {
  const width = usePaneWidth('runs');
  const column = (
    <Stack
      gap="relaxed"
      overflowY="auto"
      // In a drawer the pane fills the panel's column and scrolls inside it.
      style={{ flex: '1 1 auto', minHeight: 0, padding: '18px 12px' }}
    >
      {children}
    </Stack>
  );
  if (drawer) return column;
  return (
    <Stack gap="none" shrink position="relative" style={{ width, boxShadow: EDGE.right }}>
      {column}
      <PaneResize pane="runs" />
    </Stack>
  );
}

/** The pane's top link, back to where the reader came from. */
export function BackLink({ href, label }: { href: string; label: string }) {
  return (
    <Stack asChild direction="horizontal" align="center" gap="snug">
      <Link href={href} style={{ padding: '0 10px', textDecoration: 'none', color: 'inherit' }}>
        <Icon name="arrow-left" size="2xs" color="subtle" label="" />
        <Text size="supporting" color="muted">
          {label}
        </Text>
      </Link>
    </Stack>
  );
}

/** The open run's row, active, with its subagents indented beneath it. */
export function RunSessionRows({
  label,
  run,
  subagents,
  running,
}: {
  label: string;
  run: RunView;
  subagents: Step[];
  running: boolean;
}) {
  return (
    <>
      <SessionRow
        label={label}
        meta={formatSpan(run.durationMs)}
        active
        running={running}
        waiting={!running && (run.state === 'pending' || run.state === 'idle')}
        failed={run.state === 'failed' || run.state === 'budget_exhausted'}
      />
      <SubagentRows subagents={subagents} />
    </>
  );
}

const SubagentRows = ({ subagents }: { subagents: Step[] }) =>
  subagents.map((s) => (
    <SessionRow
      key={s.id}
      label={commandParts(s)[0] ?? ''}
      meta={s.status === 'running' ? 'now' : formatSpan(s.durationMs ?? 0)}
      running={s.status === 'running'}
      failed={s.status === 'failed'}
      indent
    />
  ));

const DOT: Record<ChainRun['outcome']['tone'], StatusDotProps['status']> = {
  good: 'healthy',
  bad: 'error',
  open: 'pending',
  quiet: 'idle',
};

/** Where the line between the runs of the chain stands, and the middle of a run's dot on it. */
const LINE_X = 13;
const DOT_Y = 18;

const ChainLine = ({ style }: { style: CSSProperties }) => (
  <Stack
    aria-hidden
    style={{
      position: 'absolute',
      left: LINE_X,
      width: 1,
      background: 'var(--color-border)',
      ...style,
    }}
  />
);

/** One run of the chain on its timeline: who, for how long, when, and how it ended if it was cut short. */
function ChainRow({
  chainRun: c,
  spanMs,
  first,
  last,
  href,
}: {
  chainRun: ChainRun;
  spanMs: number | null;
  first: boolean;
  last: boolean;
  /** Absent for the open run. */
  href?: string;
}) {
  const row = (
    <Stack
      position="relative"
      gap="none"
      style={{
        padding: '7px 10px 7px 28px',
        borderRadius: 7,
        background: c.current ? 'var(--color-surface-elevated)' : 'transparent',
      }}
    >
      <ChainLine
        style={{
          top: first ? DOT_Y : 0,
          ...(last ? { height: first ? 0 : DOT_Y } : { bottom: 0 }),
        }}
      />
      <Stack style={{ position: 'absolute', left: LINE_X - 3, top: DOT_Y - 3 }}>
        <StatusDot
          status={DOT[c.outcome.tone]}
          size="sm"
          pulse={c.running}
          role="img"
          aria-label={c.outcome.words}
        />
      </Stack>
      <Stack direction="horizontal" align="baseline" justify="between" gap="snug">
        <Text
          size="supporting"
          weight={c.current ? 'strong' : 'regular'}
          title={c.label}
          truncate
          style={{ minWidth: 0 }}
        >
          {c.label}
        </Text>
        {spanMs !== null && (
          <Text size="caption" color="subtle" tabular style={NOWRAP}>
            {formatMinutes(spanMs)}
          </Text>
        )}
      </Stack>
      <Stack direction="horizontal" align="baseline" justify="between" gap="snug">
        <Text size="caption" color="subtle" tabular style={{ lineHeight: 1.5 }}>
          {c.meta}
          {c.outcome.cut && (
            <>
              {', '}
              <Text as="span" size="caption" color="status-error">
                {c.outcome.words.toLowerCase()}
              </Text>
            </>
          )}
        </Text>
        {c.cost && (
          <Text size="caption" color="subtle" tabular style={NOWRAP}>
            {c.cost}
          </Text>
        )}
      </Stack>
    </Stack>
  );
  return href ? (
    <Stack asChild>
      <Link href={href} style={{ textDecoration: 'none', color: 'inherit' }}>
        {row}
      </Link>
    </Stack>
  ) : (
    <Stack aria-current="page">{row}</Stack>
  );
}

/** The chain: what linked its runs, what they took together, then each on a line down the pane. */
function Chain({
  chain,
  run,
  subagents,
  hrefOf,
}: {
  chain: ChainRuns;
  run: RunView;
  subagents: Step[];
  hrefOf: (c: ChainRun) => string;
}) {
  const { runs, total } = chain;
  return (
    <Stack gap="cozy">
      <Stack gap="tight" style={{ padding: '0 10px' }}>
        <Text size="supporting" weight="strong" truncate>
          {chain.linkedBy ?? 'This chain'}
        </Text>
        {total && (
          <Text size="caption" color="muted" tabular style={{ lineHeight: 1.4 }}>
            {total.words}
          </Text>
        )}
        {total?.note && (
          <Text size="caption" color="subtle" style={{ lineHeight: 1.4 }}>
            {total.note}
          </Text>
        )}
      </Stack>
      <Stack gap="none" role="list" aria-label="Runs of the chain">
        {runs.map((c, i) => (
          <Stack key={c.id} gap="none" role="listitem">
            <ChainRow
              chainRun={c}
              spanMs={c.current ? run.durationMs : c.spanMs}
              first={i === 0}
              last={i === runs.length - 1}
              {...(!c.current && { href: hrefOf(c) })}
            />
            {c.current && subagents.length > 0 && (
              <Stack gap="none" position="relative">
                {i < runs.length - 1 && <ChainLine style={{ top: 0, bottom: 0 }} />}
                <SubagentRows subagents={subagents} />
              </Stack>
            )}
          </Stack>
        ))}
      </Stack>
    </Stack>
  );
}

/** The agent's other runs, folded away beside a chain, which is what the reader follows there. */
function OtherRuns({
  agent,
  runs,
  error,
  startOpen,
  hrefOf,
}: {
  agent: string;
  runs: EarlierRun[];
  error: string | null;
  startOpen: boolean;
  hrefOf: (id: string) => string;
}) {
  const [toggled, setToggled] = useState<boolean | null>(null);
  const open = toggled ?? startOpen;
  return (
    <Collapsible open={open} onOpenChange={setToggled}>
      <CollapsibleTrigger asChild>
        <Button variant="muted" size="sm" fullWidth style={{ paddingInline: 10 }}>
          <Stack direction="horizontal" align="center" gap="snug" grow minWidth="none">
            <Text as="span" size="caption" align="start" truncate>
              Other runs of {agent}
            </Text>
            <Icon name="chevron-right" size="2xs" rotate={open ? 90 : 0} label="" />
          </Stack>
        </Button>
      </CollapsibleTrigger>
      <CollapsibleContent>
        <Stack gap="tight" paddingTop="tight">
          {error && (
            <Text size="caption" color="status-error" style={{ padding: '0 10px' }}>
              {error}
            </Text>
          )}
          {runs.map((r) => (
            <SessionRow
              key={r.id}
              label={r.label}
              meta={r.meta}
              running={r.running}
              failed={r.failed}
              href={hrefOf(r.id)}
            />
          ))}
        </Stack>
      </CollapsibleContent>
    </Collapsible>
  );
}

const WORKING: ReadonlySet<RunState> = new Set(['starting', 'active', 'completing']);

/** The run with its subagents, or the chain it is in, then the agent's other runs. */
export function SessionsPane({
  run,
  subagents,
  earlier,
  earlierError,
  chain,
  drawer,
}: {
  run: RunView;
  subagents: Step[];
  earlier: EarlierRun[];
  earlierError: string | null;
  /** The runs of the run's link chain, the open run included. */
  chain?: ChainRuns;
  /** Fills the drawer it opens in instead of standing beside the run. */
  drawer?: boolean;
}) {
  const runsQuery = useRunsQuery();
  const back =
    runsQuery === undefined
      ? APP_ROUTES.agents.detail(run.agent.slug)
      : `${APP_ROUTES.runs}${runsQuery ? `?${runsQuery}` : ''}`;
  const inChain = !!chain && chain.runs.length > 1;
  // A run of the chain shows once, in the chain.
  const others = earlier.filter((r) => !chain?.runs.some((c) => c.id === r.id));
  return (
    <PaneFrame drawer={drawer}>
      <BackLink
        href={back}
        label={runsQuery === undefined ? `Back to ${run.agent.name}` : 'All runs'}
      />
      {inChain ? (
        <Chain
          chain={chain}
          run={run}
          subagents={subagents}
          hrefOf={(c) => APP_ROUTES.agents.run(c.slug, c.id, runsQuery)}
        />
      ) : (
        <Stack gap="tight">
          <Text size="caption" color="subtle" style={{ padding: '0 10px 6px' }}>
            This run
          </Text>
          <RunSessionRows
            label="Main session"
            run={run}
            subagents={subagents}
            running={run.state !== undefined && WORKING.has(run.state)}
          />
          {chain?.error && (
            <Text size="caption" color="status-error" style={{ padding: '0 10px' }}>
              {chain.error}
            </Text>
          )}
        </Stack>
      )}
      {(others.length > 0 || earlierError) && (
        <OtherRuns
          agent={run.agent.name}
          runs={others}
          error={earlierError}
          startOpen={!inChain}
          hrefOf={(id) => APP_ROUTES.agents.run(run.agent.slug, id, runsQuery)}
        />
      )}
    </PaneFrame>
  );
}
