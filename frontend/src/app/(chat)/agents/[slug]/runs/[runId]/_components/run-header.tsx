'use client';

/**
 * @tier 3 — run-page-scoped. The run page's header: source links and branch, the title with its
 * actions, one line with the state, agent, time and spend, and the progress through the plan.
 */

import type { ReactNode } from 'react';
import Link from 'next/link';
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Heading,
  Icon,
  Progress,
  Stack,
  StatusDot,
  Text,
  type IconName,
} from '@keelgate/hades';
import { AgentAvatar, isAgentBusy, RUN_AVATAR_STATE, RunSourceChips } from '@keelgate/components';
import { useRunLayout } from '../_lib/run-layout';
import { waitWords } from '@keelgate/lib/run-wait';
import type { QueuedRun } from '@keelgate/shared/api';
import { clockOf, formatSpan, type RunView } from '../_lib/run-view';
import { branchName, TOUCH } from '../_lib/run-styles';

function planProgress(run: RunView): { done: number; total: number } | null {
  const plan = [...run.entries].reverse().find((e) => e.type === 'plan');
  if (!plan || plan.type !== 'plan' || plan.plan.items.length === 0) return null;
  return {
    done: plan.plan.items.filter((i) => i.status === 'done').length,
    total: plan.plan.items.length,
  };
}

/**
 * The run's state in a word or two, with the icon and colour the header and end line share.
 * `null` while the state is unknown, so nothing is shown rather than a wrong state.
 */
export function stateLabel(run: RunView): {
  label: string;
  icon: IconName;
  tone: 'accent' | 'status-error' | 'status-degraded' | 'muted';
} | null {
  if (run.state === undefined) return null;
  switch (run.state) {
    case 'active':
      return { label: 'Working', icon: 'loader', tone: 'accent' };
    case 'idle':
      return run.handedTo
        ? { label: 'Handed on', icon: 'arrow-right', tone: 'muted' }
        : { label: 'Waiting for a reply', icon: 'pause', tone: 'status-degraded' };
    case 'pending':
      return { label: 'Queued', icon: 'clock', tone: 'muted' };
    case 'starting':
      return { label: 'Starting', icon: 'loader', tone: 'muted' };
    case 'completing':
      return { label: 'Finishing', icon: 'loader', tone: 'muted' };
    case 'budget_exhausted':
      return { label: 'Budget spent', icon: 'circle-alert', tone: 'status-error' };
    case 'failed':
      return { label: 'Failed', icon: 'circle-alert', tone: 'status-error' };
    case 'terminated':
      return { label: 'Stopped', icon: 'circle-check', tone: 'muted' };
    default:
      return { label: 'Completed', icon: 'circle-check', tone: 'muted' };
  }
}

/** The "…" menu a phone shows in place of the Trace button. */
function MoreMenu({ traceUrl }: { traceUrl: string }) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button size="icon" variant="ghost" aria-label="More actions" style={TOUCH}>
          <Icon name="more-horizontal" size="2xs" label="" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent>
        <DropdownMenuItem asChild>
          <Link href={traceUrl} target="_blank" rel="noopener noreferrer">
            <Icon name="activity" size="2xs" label="" />
            Trace
          </Link>
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

export function RunHeader({
  run,
  wait,
  waitAction,
  folded = false,
  onSessions,
  onDetails,
}: {
  run: RunView;
  /** What a queued run waits for, once it is known. */
  wait?: QueuedRun | undefined;
  /** What a person can do about it. */
  waitAction?: ReactNode;
  /** A phone reading down the thread keeps one title line. */
  folded?: boolean;
  /** Opens the sessions drawer when the pane is folded away. */
  onSessions?: () => void;
  /** Opens the details sheet when the rail is folded away. */
  onDetails?: () => void;
}) {
  const phone = useRunLayout() === 'phone';
  const progress = planProgress(run);
  // The header shows the run's own branch, never one another run in its chain holds.
  const branch = run.sources.find((s) => s.kind === 'branch' && s.origin !== 'inherited');
  const status = stateLabel(run);
  // Between tool calls an active run is thinking, which the composer's strip says in words.
  const pose =
    run.state === undefined
      ? 'idle'
      : run.state === 'active' && !run.activity
        ? 'thinking'
        : RUN_AVATAR_STATE[run.state];
  const avatar = (size: 28 | 40) => (
    <AgentAvatar slug={run.agent.slug} size={size} state={pose} live={isAgentBusy(pose)} />
  );
  const spend = run.spend.limitUsd
    ? `$${run.spend.usd.toFixed(2)} of $${run.spend.limitUsd.toFixed(2)}`
    : `$${run.spend.usd.toFixed(2)}`;

  const source = (
    <Stack
      direction="horizontal"
      align="center"
      gap="snug"
      minWidth="none"
      overflow={phone ? 'auto' : undefined}
      style={phone ? { scrollbarWidth: 'none', whiteSpace: 'nowrap', flex: 1 } : undefined}
    >
      {onSessions && (
        <Button
          size={phone ? 'icon' : 'icon-sm'}
          variant="ghost"
          aria-label="Sessions"
          onClick={onSessions}
          {...(phone && { style: TOUCH })}
        >
          <Icon name="panel-left" size="2xs" label="" />
        </Button>
      )}
      <RunSourceChips sources={run.sources} max={1} />
      {/* A phone has room for the source and no more. */}
      {!phone && branch && (
        <Stack direction="horizontal" align="center" gap="tight">
          <Icon name="git-branch" size="2xs" color="subtle" label="" />
          <Text size="supporting" color="muted" mono>
            {branchName(branch.label)}
          </Text>
        </Stack>
      )}
    </Stack>
  );

  // A phone's title gives up its second line as the reader goes down the thread.
  const title = (
    <Stack
      minWidth="none"
      title={run.summary}
      // The wide heading is clamped here; a phone clamps its text, which draws the ellipsis, and
      // this box only animates the height.
      style={
        phone
          ? { overflow: 'hidden', maxHeight: folded ? '1.9rem' : '3.75rem', ...slide() }
          : clampTo(2)
      }
    >
      {phone ? (
        <Stack role="heading" aria-level={2}>
          <Text as="span" size="lead" weight="strong" style={clampTo(folded ? 1 : 2)}>
            {run.summary}
          </Text>
        </Stack>
      ) : (
        <Heading variant="subsection">{run.summary}</Heading>
      )}
    </Stack>
  );

  const stateLine = (
    <Stack direction="horizontal" align="center" wrap style={{ columnGap: 12, rowGap: 4 }}>
      {phone && avatar(28)}
      {status && (
        <Stack direction="horizontal" align="center" gap="tight" shrink={false}>
          {status.icon === 'loader' ? (
            // The avatar beside it moves already.
            <StatusDot status="pending" size="sm" />
          ) : (
            <Icon
              name={status.icon}
              size="2xs"
              color={status.tone === 'muted' ? 'subtle' : status.tone}
              label=""
            />
          )}
          <Text size="supporting" weight="emphasis" color={status.tone}>
            {status.label}
          </Text>
        </Stack>
      )}
      {!phone && <Fact>{run.agent.name}</Fact>}
      {!phone && run.startedAt && (
        <Fact>
          {run.state === 'pending' ? 'since' : 'started'} {clockOf(run.startedAt)}
        </Fact>
      )}
      <Fact>{formatSpan(run.durationMs)}</Fact>
      <Fact>{spend}</Fact>
      {run.actingFor && <Fact>acts for {run.actingFor}</Fact>}
      {!phone && progress && (
        <Fact>
          Plan {progress.done} of {progress.total}
        </Fact>
      )}
    </Stack>
  );

  const waiting = wait && (
    <>
      <Text size="supporting" color="muted">
        {waitWords(wait, clockOf)}
      </Text>
      {waitAction}
    </>
  );

  const bar = progress && (
    <Progress
      label="Progress through the plan"
      value={(progress.done / progress.total) * 100}
      size="hairline"
    />
  );

  if (phone) {
    return (
      <Stack gap="tight" style={{ padding: '6px 16px 10px' }}>
        <Stack direction="horizontal" align="center" gap="snug" style={{ minHeight: 44 }}>
          {source}
          {onDetails && (
            <Button
              size="icon"
              variant="ghost"
              aria-label="Details"
              onClick={onDetails}
              style={TOUCH}
            >
              <Icon name="info" size="2xs" label="" />
            </Button>
          )}
          {run.traceUrl && <MoreMenu traceUrl={run.traceUrl} />}
        </Stack>
        {title}
        {stateLine}
        {waiting}
        {bar}
      </Stack>
    );
  }

  return (
    <Stack gap="snug" style={{ padding: '22px 32px 14px' }}>
      {source}
      <Stack direction="horizontal" justify="between" align="center" gap="relaxed">
        <Stack direction="horizontal" align="center" gap="cozy" minWidth="none">
          {avatar(40)}
          {title}
        </Stack>
        <Stack direction="horizontal" align="center" gap="snug" shrink={false}>
          {run.traceUrl && (
            <Button size="sm" variant="ghost" asChild>
              <Link href={run.traceUrl} target="_blank" rel="noopener noreferrer">
                <Icon name="activity" size="2xs" label="" />
                Trace
              </Link>
            </Button>
          )}
          {onDetails && (
            <Button size="sm" variant="ghost" onClick={onDetails}>
              <Icon name="info" size="2xs" label="" />
              Details
            </Button>
          )}
        </Stack>
      </Stack>
      {/* Under the title, past the mark. */}
      <Stack gap="tight" style={{ paddingInlineStart: 52 }}>
        {stateLine}
        {waiting}
      </Stack>
      {bar}
    </Stack>
  );
}

/** One of the state line's facts. */
function Fact({ children }: { children: ReactNode }) {
  return (
    <Text as="span" size="supporting" color="muted" tabular>
      {children}
    </Text>
  );
}

/** The folding title's movement, left out for a person who asks for less motion. */
const slide = () =>
  typeof window !== 'undefined' && window.matchMedia?.('(prefers-reduced-motion: reduce)').matches
    ? {}
    : { transition: 'max-height 160ms' };

/** Ends text at its last allowed line with an ellipsis. */
const clampTo = (lines: number) =>
  ({
    display: '-webkit-box',
    WebkitLineClamp: lines,
    WebkitBoxOrient: 'vertical',
    overflow: 'hidden',
  }) as const;
