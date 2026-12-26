'use client';

/**
 * @tier 3 — run-page-scoped. The run page as a three-pane workspace: sessions on the left, the run
 * read as a document in the middle, and the run's facts in a rail on the right. Panes fold into a
 * drawer and a sheet as the page narrows.
 */

import { useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import {
  BottomSheet,
  Button,
  Icon,
  SidePanel,
  SidePanelAccessibleTitle,
  SidePanelHeader,
  Stack,
  TooltipProvider,
} from '@keelgate/hades';
import { useHasScope } from '@keelgate/app/(dashboard)/_components/permissions-provider';
import { useRunQueue } from '@keelgate/components';
import { useRunContext } from '../_context/run-context';
import { useFollow } from '../_hooks/use-follow';
import { useNow } from '../_hooks/use-now';
import { useChainRuns } from '../_hooks/use-chain-runs';
import { HandedOn } from './handed-on';
import { nextFolded, RunLayoutContext, useOwnLayout, type RunLayout } from '../_lib/run-layout';
import { earlierRunsOf, toRunView } from '../_lib/to-run-view';
import { elapsedMs, ENDED, rowsOf, type Row, type RunView } from '../_lib/run-view';
import { EDGE, READING_WIDTH } from '../_lib/run-styles';
import { ConnectionBanner } from './connection-banner';
import { RunRail } from './run-rail';
import { RunLoadFailure, RunLoading } from './run-load-state';
import { RunHeader } from './run-header';
import { MoveToFront } from './move-to-front';
import { RunThread } from './run-thread';
import { Composer } from './run-composer';
import { RerunOf } from './run-again';
import { EndLine } from './run-end-line';
import { SaveCase } from './run-save-case';
import { SessionsPane } from './sessions-pane';

/** What a page that hosts the run draws in the left pane instead of the run's sessions. */
type RunPaneSlot = (p: { run: RunView; rows: Row[]; drawer?: boolean }) => ReactNode;

/** A composer handed over by another page: where it stood and that page's layout. */
export interface RunPageEnter {
  from: DOMRect;
  layout: RunLayout;
}

/** The run page, fed by the run context. `height` is the page's; a framed preview passes its device's. */
export function RunPage({
  height = 'var(--page-height, 100dvh)',
  pane,
  enter,
}: {
  height?: string;
  pane?: RunPaneSlot;
  enter?: RunPageEnter;
}) {
  const ctx = useRunContext();
  const live = !ENDED.has(ctx.runState ?? 'pending');
  // A message an ended run refused stays in its composer until the reader leaves.
  const composing = live || !!ctx.closedDraft;
  const now = useNow(live);
  const canRaiseBudget = useHasScope('platform:budgets:write');
  // The view and its rows rebuild when the run changes, not on the clock's tick or with each word
  // the agent writes: those are the thread's own.
  const base = useMemo(() => toRunView(ctx), [ctx]);
  const rows = useMemo(() => rowsOf(base.entries), [base.entries]);
  const earlier = useMemo(() => earlierRunsOf(ctx.earlierRuns), [ctx.earlierRuns]);
  const chain = useChainRuns(base.id, ctx.run?.link_chain_id, Boolean(ctx.run?.started_by));
  const { queue, reload } = useRunQueue(base.state === 'pending' ? [base.id] : []);
  const wait = queue.get(base.id);
  const handedTo = chain.handedTo.at(-1)?.label;
  const run = useMemo(
    () => ({ ...base, durationMs: elapsedMs(base, now), ...(handedTo && { handedTo }) }),
    [base, now, handedTo],
  );

  // Layout follows the page's own width, so a framed preview lays out like its device.
  const [layout, rootRef] = useOwnLayout(enter?.layout);
  // Nothing is drawn as the run's until it is read. A composer handed over by the chat page already
  // has a run to show.
  const loading = !ctx.run && !enter;
  const drawn = !loading && !ctx.loadError;
  const [sheet, setSheet] = useState<'sessions' | 'details' | null>(null);
  const sessionsPane = layout === 'wide';
  const railPane = layout === 'wide' || layout === 'laptop';

  // The spacer under the thread tracks the floating composer, so the last entry stops just above it.
  const [composerHeight, setComposerHeight] = useState(0);
  const composerRef = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const el = composerRef.current;
    if (!el) return;
    const observer = new ResizeObserver(() => setComposerHeight(el.offsetHeight));
    observer.observe(el);
    return () => observer.disconnect();
  }, [composing, drawn]);

  const { scroller: threadRef, away, toLatest } = useFollow(drawn);
  const [folded, setFolded] = useState(false);
  useLayoutEffect(() => {
    const el = threadRef.current;
    if (!el) return;
    const onScroll = () => setFolded((now) => nextFolded(now, el));
    el.addEventListener('scroll', onScroll, { passive: true });
    return () => el.removeEventListener('scroll', onScroll);
  }, [threadRef, drawn]);

  const sessions = (drawer?: boolean) =>
    pane ? (
      pane({ run, rows, drawer })
    ) : (
      <SessionsPane
        run={run}
        rows={rows}
        earlier={earlier}
        earlierError={ctx.earlierRunsError}
        chain={chain}
        drawer={drawer}
      />
    );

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
          {/* One root for every state, so the layout stays measured across them. */}
          {ctx.loadError ? (
            <RunLoadFailure
              status={ctx.loadStatus}
              message={ctx.loadError}
              onRetry={ctx.retryLoad}
            />
          ) : loading ? (
            <RunLoading layout={layout} />
          ) : (
            <>
              {sessionsPane && sessions()}
              <Stack grow minWidth="none" gap="none" overflow="hidden" style={{ height }}>
                <Stack style={{ boxShadow: EDGE.bottom }}>
                  <RunHeader
                    run={run}
                    wait={wait}
                    waitAction={wait && <MoveToFront wait={wait} onMoved={reload} />}
                    folded={layout === 'phone' && folded}
                    onSessions={sessionsPane ? undefined : () => setSheet('sessions')}
                    onDetails={railPane ? undefined : () => setSheet('details')}
                  />
                </Stack>
                <ConnectionBanner />
                {/* The thread scrolls the full height; a live composer floats over its foot. */}
                <Stack gap="none" position="relative" style={{ flex: '1 1 0', minHeight: 0 }}>
                  <Stack
                    ref={threadRef}
                    overflowY="auto"
                    style={{
                      flex: '1 1 0',
                      minHeight: 0,
                      scrollbarWidth: 'none',
                      padding: layout === 'phone' ? '20px 16px 0' : '28px 32px 0',
                    }}
                  >
                    {/* One child, whose height is all that the reader can scroll through. */}
                    <Stack gap="none" shrink>
                      <Stack
                        gap="relaxed"
                        style={{ maxWidth: READING_WIDTH, width: '100%', margin: '0 auto' }}
                      >
                        {ctx.run?.rerun_of && (
                          <RerunOf slug={run.agent.slug} runId={ctx.run.rerun_of} />
                        )}
                        <RunThread agentSlug={run.agent.slug} />
                        <HandedOn runs={chain.handedTo} />
                      </Stack>
                      {/* Room to scroll the last entry above the composer. Safari drops a scroller's bottom padding. */}
                      <Stack shrink style={{ height: composing ? composerHeight : 28 }} />
                    </Stack>
                  </Stack>
                  {away && live && (
                    <Stack
                      position="absolute"
                      align="center"
                      style={{ left: 0, right: 0, bottom: composerHeight - 20, zIndex: 1 }}
                    >
                      <Button variant="secondary" size="xs" shape="pill" onClick={toLatest}>
                        <Icon name="arrow-down" size="2xs" label="" />
                        Latest
                      </Button>
                    </Stack>
                  )}
                  {composing && (
                    <Stack
                      ref={composerRef}
                      position="absolute"
                      style={{
                        left: 0,
                        right: 0,
                        bottom: 0,
                        paddingTop: 32,
                        background:
                          'linear-gradient(to top, var(--color-background) 60%, transparent)',
                      }}
                    >
                      <Composer run={run} enterFrom={enter?.from} />
                    </Stack>
                  )}
                </Stack>
                {!composing && (
                  <EndLine
                    run={run}
                    canRaiseBudget={canRaiseBudget}
                    canRun={!!ctx.agentType?.can_run}
                    canRunAgain={!!ctx.canSteer}
                    saveCase={<SaveCase />}
                  />
                )}
              </Stack>
              {railPane && <RunRail run={run} chain={chain.runs} />}
              <SidePanel
                side="left"
                width={320}
                open={sheet === 'sessions' && !sessionsPane}
                onClose={() => setSheet(null)}
              >
                <SidePanelAccessibleTitle>Sessions</SidePanelAccessibleTitle>
                {sessions(true)}
              </SidePanel>
              {layout === 'phone' ? (
                <BottomSheet
                  open={sheet === 'details'}
                  onOpenChange={(open) => !open && setSheet(null)}
                  title="Run details"
                >
                  <RunRail run={run} sheet chain={chain.runs} />
                </BottomSheet>
              ) : (
                <SidePanel
                  open={sheet === 'details' && !railPane}
                  onClose={() => setSheet(null)}
                  width={340}
                >
                  <SidePanelHeader title="Run details" />
                  <RunRail run={run} sheet chain={chain.runs} />
                </SidePanel>
              )}
            </>
          )}
        </Stack>
      </TooltipProvider>
    </RunLayoutContext.Provider>
  );
}
