'use client';

/**
 * @tier 3 — run-page-scoped. The run page's header: the title with its actions, one line with the
 * state, agent, time and spend, and the progress through the plan. Its links are in the rail, and
 * stand here where the rail is folded away.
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
import { isSafeUrl } from '@keelgate/lib/safe-url';
import { clockOf, ENDED, formatSpan, type RunView } from '../_lib/run-view';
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
  tone: 'accent' | 'status-healthy' | 'status-error' | 'status-degraded' | 'muted';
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
      return { label: 'Completed', icon: 'circle-check', tone: 'status-healthy' };
  }
}

/** The pull request the run is about, or the first it opened; never one another run in its chain holds. */
function pullRequestOf(run: RunView): { label: string; url: string } | null {
  const own = run.sources.filter((s) => s.origin !== 'inherited' && isSafeUrl(s.url));
  const found =
    own.find((s) => s.kind === 'pull_request' || s.object?.kind === 'pull_request') ??
    own.find((s) => /^(PR #|MR !)\d+/.test(s.label));
  return found ? { label: found.label, url: found.url } : null;
}

/** The "…" menu: what a reader needs now and then, and on a phone every link of the header. */
function MoreMenu({ links }: { links: { label: string; icon: IconName; url: string }[] }) {
  const phone = useRunLayout() === 'phone';
  if (links.length === 0) return null;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          size={phone ? 'icon' : 'sm'}
          variant={phone ? 'ghost' : 'outline'}
          aria-label="More actions"
          {...(phone && { style: TOUCH })}
        >
          <Icon name="more-horizontal" size="2xs" label="" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent>
        {links.map((l) => (
          <DropdownMenuItem key={l.label} asChild>
            <Link href={l.url} target="_blank" rel="noopener noreferrer">
              <Icon name={l.icon} size="2xs" label="" />
              {l.label}
            </Link>
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

export function RunHeader({
  run,
  wait,
  waitAction,
  actions,
  folded = false,
  onSessions,
  onDetails,
}: {
  run: RunView;
  /** What a queued run waits for, once it is known. */
  wait?: QueuedRun | undefined;
  /** What a person can do about it. */
  waitAction?: ReactNode;
  /** What a person can start from a run that is over. A phone has them under the result. */
  actions?: ReactNode;
  /** A phone reading down the page keeps one title line. */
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
  const pullRequest = pullRequestOf(run);
  const ended = run.state !== undefined && ENDED.has(run.state);
  const spend = run.spend.limitUsd
    ? `$${run.spend.usd.toFixed(2)} of $${run.spend.limitUsd.toFixed(2)}`
    : `$${run.spend.usd.toFixed(2)}`;

  const sessionsButton = onSessions && (
    <Button
      size={phone ? 'icon' : 'icon-sm'}
      variant="ghost"
      aria-label="Sessions"
      onClick={onSessions}
      {...(phone && { style: TOUCH })}
    >
      <Icon name="panel-left" size="2xs" label="" />
    </Button>
  );

  const source = (
    <Stack
      direction="horizontal"
      align="center"
      gap="snug"
      minWidth="none"
      overflow={phone ? 'auto' : undefined}
      style={phone ? { scrollbarWidth: 'none', whiteSpace: 'nowrap', flex: 1 } : undefined}
    >
      {sessionsButton}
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
        <Stack role="heading" aria-level={1}>
          <Text as="span" size="lead" weight="strong" style={clampTo(folded ? 1 : 2)}>
            {run.summary}
          </Text>
        </Stack>
      ) : (
        <Heading variant="subsection" level={1}>
          {run.summary}
        </Heading>
      )}
    </Stack>
  );

  const stateLine = (
    <Stack direction="horizontal" align="center" wrap style={{ columnGap: 12, rowGap: 4 }}>
      {phone && (
        <AgentAvatar slug={run.agent.slug} size={28} state={pose} live={isAgentBusy(pose)} />
      )}
      {status && (
        <Stack direction="horizontal" align="center" gap="tight" shrink={false}>
          {status.icon === 'loader' || run.state === 'completed' ? (
            // On a phone the avatar beside it moves already.
            <StatusDot
              status={run.state === 'completed' ? 'healthy' : 'pending'}
              size="sm"
              pulse={!phone && !ended}
            />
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
      <Fact>
        {!phone && run.startedAt && `${clockOf(run.startedAt)}, `}
        {formatSpan(run.durationMs)}
      </Fact>
      <Fact>{spend}</Fact>
      {run.actingFor && <Fact>acts for {run.actingFor}</Fact>}
      {/* A plan that was seen through says no more once the run is over. */}
      {!phone && progress && (!ended || progress.done < progress.total) && (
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

  const openPullRequest = pullRequest
    ? [
        {
          label: `Open ${pullRequest.label}`,
          icon: 'external-link' as const,
          url: pullRequest.url,
        },
      ]
    : [];
  const trace = run.traceUrl
    ? [{ label: 'Trace', icon: 'activity' as const, url: run.traceUrl }]
    : [];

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
          <MoreMenu links={[...openPullRequest, ...trace]} />
        </Stack>
        {title}
        {stateLine}
        {waiting}
        {!ended && bar}
      </Stack>
    );
  }

  return (
    <Stack gap="snug" style={{ padding: '20px 32px 0' }}>
      {/* The rail holds the links; without it they stand here. */}
      {onDetails && source}
      <Stack direction="horizontal" justify="between" align="start" gap="relaxed">
        <Stack direction="horizontal" align="start" gap="snug" minWidth="none">
          {!onDetails && sessionsButton}
          <Stack gap="snug" minWidth="none">
            {title}
            {stateLine}
            {waiting}
          </Stack>
        </Stack>
        <Stack direction="horizontal" align="start" gap="snug" shrink>
          {pullRequest && !onDetails && (
            <Button size="sm" variant="outline" asChild>
              <Link href={pullRequest.url} target="_blank" rel="noopener noreferrer">
                Open {pullRequest.label}
              </Link>
            </Button>
          )}
          {actions}
          {onDetails && (
            <Button size="sm" variant="outline" onClick={onDetails}>
              <Icon name="info" size="2xs" label="" />
              Details
            </Button>
          )}
          <MoreMenu links={onDetails ? [...openPullRequest, ...trace] : trace} />
        </Stack>
      </Stack>
      {!ended && bar}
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
