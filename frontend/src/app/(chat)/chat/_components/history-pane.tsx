'use client';

/**
 * @tier 3 — chat-scoped. The chat page's left pane: the way to Runs, a new run, then the runs the viewer
 * started, newest first. The open run shows its subagents beneath it, as the sessions pane does.
 */

import { Button, Skeleton, Stack, Text } from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { earlierRunsOf } from '@keelgate/app/(chat)/agents/[slug]/runs/[runId]/_lib/to-run-view';
import {
  ENDED,
  type RunView,
  type Step,
} from '@keelgate/app/(chat)/agents/[slug]/runs/[runId]/_lib/run-view';
import {
  BackLink,
  PaneFrame,
  RunSessionRows,
  SessionRow,
} from '@keelgate/app/(chat)/agents/[slug]/runs/[runId]/_components/sessions-pane';
import type { OwnRuns } from '../_hooks/use-own-runs';

/** The run open beside the pane, with its subagents. */
interface OpenRun {
  run: RunView;
  subagents: Step[];
}

export function HistoryPane({
  own,
  open,
  drawer,
}: {
  own: OwnRuns;
  open?: OpenRun;
  drawer?: boolean;
}) {
  const others = own.runs
    .filter((r) => r.id !== open?.run.id)
    .map((r) => ({ ...earlierRunsOf([r])[0]!, slug: r.agent_slug }));
  return (
    <PaneFrame drawer={drawer}>
      <BackLink href={APP_ROUTES.runs} label="Runs" />
      <SessionRow
        icon="edit"
        label="New run"
        meta=""
        href={open ? APP_ROUTES.chat : undefined}
        active={!open}
      />
      <Stack gap="tight">
        <Text size="caption" color="subtle" style={{ padding: '0 10px 6px' }}>
          Your runs
        </Text>
        {own.error && (
          <Stack gap="tight" align="start" style={{ padding: '0 10px' }}>
            <Text size="caption" color="status-error" role="alert">
              Your runs did not load.
            </Text>
            {own.retry && (
              <Button variant="outline" size="xs" onClick={own.retry}>
                Try again
              </Button>
            )}
          </Stack>
        )}
        {!own.loaded && (
          <Stack
            gap="snug"
            role="status"
            aria-label="Loading your runs"
            style={{ padding: '0 10px' }}
          >
            <Skeleton width="full" size="sm" />
            <Skeleton width="three-quarters" size="sm" />
            <Skeleton width="full" size="sm" />
          </Stack>
        )}
        {open && (
          // A run just started is pending or starting, which reads as working, not done.
          <RunSessionRows
            label={open.run.summary}
            run={open.run}
            subagents={open.subagents}
            running={open.run.state !== 'idle' && !ENDED.has(open.run.state ?? 'pending')}
          />
        )}
        {others.map((r) => (
          <SessionRow
            key={r.id}
            label={r.label}
            meta={r.meta}
            running={r.running}
            waiting={r.waiting}
            failed={r.failed}
            href={r.slug ? APP_ROUTES.agents.chatRun(r.slug, r.id) : undefined}
          />
        ))}
        {!open && others.length === 0 && own.loaded && !own.error && (
          <Text size="caption" color="subtle" style={{ padding: '0 10px' }}>
            Runs you start appear here.
          </Text>
        )}
      </Stack>
    </PaneFrame>
  );
}
