'use client';

/**
 * @tier 3 — run-page-scoped. The run page as a three-pane workspace: runs on the left, the run in the
 * middle as its result, its activity and its changes, and its facts in a rail on the right. Panes fold
 * into a drawer and a sheet as the page narrows.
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
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
  Text,
  TooltipProvider,
} from '@keelgate/hades';
import { useHasScope } from '@keelgate/app/(dashboard)/_components/permissions-provider';
import { useRunQueue } from '@keelgate/components';
import { useRunContext } from '../_context/run-context';
import { useFollow } from '../_hooks/use-follow';
import { useNow } from '../_hooks/use-now';
import { useChainRuns } from '../_hooks/use-chain-runs';
import { useRunPlace, type RunTab } from '../_hooks/use-run-place';
import { changedFiles, countsOf } from '../_lib/run-activity';
import { nextFolded, RunLayoutContext, useOwnLayout, type RunLayout } from '../_lib/run-layout';
import { earlierRunsOf, toRunView } from '../_lib/to-run-view';
import { elapsedMs, ENDED, STARTING, subagentsOf, type RunView, type Step } from '../_lib/run-view';
import { columnStyle, EDGE } from '../_lib/run-styles';
import { ConnectionBanner } from './connection-banner';
import { RunActions } from './run-actions';
import { RunActivity } from './run-activity';
import { RunChanges } from './run-changes';
import { Grades, RunRail } from './run-rail';
import { RunLoadFailure, RunLoading } from './run-load-state';
import { RunHeader, stateLabel } from './run-header';
import { MoveToFront } from './move-to-front';
import { RecordDeleted } from './run-outcome';
import { RunResult } from './run-result';
import { RunStart } from './run-start';
import { Composer } from './run-composer';
import { RerunOf } from './run-again';
import { SaveCase } from './run-save-case';
import { SessionsPane } from './sessions-pane';

/** What a page that hosts the run draws in the left pane instead of the run's sessions. */
type RunPaneSlot = (p: { run: RunView; subagents: Step[]; drawer?: boolean }) => ReactNode;

/** A composer handed over by another page: where it stood and that page's layout. */
export interface RunPageEnter {
  from: DOMRect;
  layout: RunLayout;
}

/** At the foot of what an ended run did: how it ended, and the way to its result. */
function Ended({ run, onResult }: { run: RunView; onResult: () => void }) {
  const status = stateLabel(run);
  if (!status) return null;
  return (
    <Stack
      direction="horizontal"
      align="center"
      gap="snug"
      style={{ marginTop: 12, padding: '12px 8px 0', boxShadow: EDGE.top }}
    >
      <Icon
        name={status.icon}
        size="2xs"
        color={status.tone === 'muted' ? 'subtle' : status.tone}
        label=""
      />
      <Text size="supporting" weight="emphasis">
        {status.label}
      </Text>
      <Button variant="ghost" size="xs" onClick={onResult}>
        See the result
      </Button>
    </Stack>
  );
}

/** A tab's name with how many it holds. */
function Tab({ value, label, count }: { value: RunTab; label: string; count?: number }) {
  return (
    <TabsTrigger value={value}>
      {label}
      {count !== undefined && (
        <>
          {' '}
          <Text as="span" size="supporting" color="subtle" tabular style={{ lineHeight: 1 }}>
            {count}
          </Text>
        </>
      )}
    </TabsTrigger>
  );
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
  // What was being written when the run ended stays in its composer until the reader leaves, and so
  // does a message that the ended run refused.
  const [writing, setWriting] = useState(false);
  const composing = live || writing || ctx.refusedAsEnded;
  const now = useNow(live);
  const canRaiseBudget = useHasScope('platform:budgets:write');
  // The view and its rows rebuild when the run changes, not on the clock's tick or with each word
  // the agent writes: those are the thread's own.
  const base = useMemo(() => toRunView(ctx), [ctx]);
  const subagents = useMemo(() => subagentsOf(base.entries), [base.entries]);
  const files = useMemo(() => changedFiles(base.entries), [base.entries]);
  const calls = useMemo(() => countsOf(base.entries).all, [base.entries]);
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

  // The way back to the latest entry stands just above the composer.
  const [composerHeight, setComposerHeight] = useState(0);
  const composerRef = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const el = composerRef.current;
    if (!el) return;
    const observer = new ResizeObserver(() => setComposerHeight(el.offsetHeight));
    observer.observe(el);
    return () => observer.disconnect();
  }, [composing, drawn]);

  // A run opens on what the reader comes for: what a run at work does, and what any other came to. A
  // conversation on the chat page goes on where it stands. That holds while the page is open, so that
  // a run that ends does not take its activity from under the reader.
  const { place, go, leave } = useRunPlace();
  const [opened, setOpened] = useState<{ id: string; atWork: boolean; tab: RunTab } | null>(null);
  if (drawn && base.state !== undefined && opened?.id !== base.id) {
    const over = !live || (base.state === 'idle' && !pane);
    setOpened({ id: base.id, atWork: live && !over, tab: over ? 'result' : 'activity' });
  }
  const usual = opened?.tab ?? 'activity';
  // Changes is there once the run has edits. A link to it waits for them.
  const tab = place.tab === 'changes' && files.length === 0 ? usual : (place.tab ?? usual);
  const onTab = (next: string) => go({ tab: next as RunTab, show: place.show });
  const onFilter = (show: typeof place.show) => go({ tab: 'activity', show });

  const {
    scroller: threadRef,
    away,
    toLatest,
  } = useFollow(drawn && tab, tab === 'activity' && live);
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
      pane({ run, subagents, drawer })
    ) : (
      <SessionsPane
        run={run}
        subagents={subagents}
        earlier={earlier}
        earlierError={ctx.earlierRunsError}
        chain={chain}
        drawer={drawer}
      />
    );

  const phone = layout === 'phone';
  const may = { run: !!ctx.agentType?.can_run, again: !!ctx.canSteer };
  const actions = <RunActions run={run} may={may} />;
  const side = phone ? 16 : 32;
  const rerunOf = ctx.run?.rerun_of && <RerunOf slug={run.agent.slug} runId={ctx.run.rerun_of} />;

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
              <Tabs value={tab} onValueChange={onTab} asChild>
                <Stack grow minWidth="none" gap="none" overflow="hidden" style={{ height }}>
                  <Stack gap="none" minWidth="none" style={{ boxShadow: EDGE.bottom }}>
                    <Stack gap="none" minWidth="none" style={columnStyle(side)}>
                      <RunHeader
                        run={run}
                        wait={wait}
                        waitAction={wait && <MoveToFront wait={wait} onMoved={reload} />}
                        actions={actions}
                        folded={phone && folded}
                        onSessions={sessionsPane ? undefined : () => setSheet('sessions')}
                        onDetails={railPane ? undefined : () => setSheet('details')}
                      />
                      <Stack
                        minWidth="none"
                        paddingTop={phone ? undefined : 'snug'}
                        style={{ paddingInline: side - 16 }}
                      >
                        {/* The header's own line runs on under it, across the whole pane. */}
                        <TabsList aria-label="Parts of the run" style={{ boxShadow: 'none' }}>
                          <Tab value="result" label="Result" />
                          <Tab
                            value="activity"
                            label="Activity"
                            count={run.recordDeleted ? undefined : calls}
                          />
                          {files.length > 0 && (
                            <Tab value="changes" label="Changes" count={files.length} />
                          )}
                        </TabsList>
                      </Stack>
                    </Stack>
                  </Stack>
                  <ConnectionBanner />
                  {/* The open tab scrolls the full height; a live composer sticks to its foot. */}
                  <Stack gap="none" position="relative" style={{ flex: '1 1 0', minHeight: 0 }}>
                    <Stack
                      ref={threadRef}
                      overflowY="auto"
                      style={{ flex: '1 1 0', minHeight: 0, paddingInline: side }}
                    >
                      {/* One child, whose height is all that the reader can scroll through. */}
                      <Stack gap="none" shrink style={{ minHeight: '100%' }}>
                        <Stack gap="none" minWidth="none" style={columnStyle()}>
                          <TabsContent value="result">
                            <Stack gap="relaxed" paddingTop="snug">
                              {rerunOf}
                              <RunResult
                                run={run}
                                files={files}
                                handedTo={chain.handedTo}
                                canRaiseBudget={canRaiseBudget}
                                may={may}
                                onActivity={(show) => leave({ tab: 'activity', show })}
                                onFile={(file) => leave({ tab: 'changes', file: file ?? null })}
                                grades={railPane ? undefined : <Grades run={run} />}
                                actions={
                                  !live && (
                                    <Stack direction="horizontal" align="center" gap="snug" wrap>
                                      {phone && actions}
                                      <SaveCase />
                                    </Stack>
                                  )
                                }
                              />
                            </Stack>
                          </TabsContent>
                          <TabsContent value="activity">
                            <Stack gap="snug">
                              {rerunOf}
                              <RunActivity
                                filter={place.show}
                                onFilter={onFilter}
                                unfolded={opened?.atWork ?? true}
                                start={
                                  run.recordDeleted ? (
                                    <RecordDeleted record={run.recordDeleted} />
                                  ) : (
                                    run.state &&
                                    STARTING.includes(run.state) && <RunStart run={run} />
                                  )
                                }
                              />
                              {!live && (
                                <Ended run={run} onResult={() => leave({ tab: 'result' })} />
                              )}
                            </Stack>
                          </TabsContent>
                          <TabsContent value="changes">
                            <RunChanges files={files} at={place.file} />
                          </TabsContent>
                        </Stack>
                        {composing ? (
                          // Inside what scrolls, so that the wheel works over it and beside it, and
                          // the scrollbar is free down to its end.
                          <Stack
                            ref={composerRef}
                            data-composer
                            shrink
                            style={{
                              position: 'sticky',
                              bottom: 0,
                              zIndex: 1,
                              marginTop: 'auto',
                              marginInline: -side,
                              paddingTop: 32,
                              background:
                                'linear-gradient(to top, var(--color-background) 60%, transparent)',
                            }}
                          >
                            <Composer
                              run={run}
                              enterFrom={enter?.from}
                              onWriting={live ? setWriting : undefined}
                            />
                          </Stack>
                        ) : (
                          // Safari drops a scroller's bottom padding.
                          <Stack shrink style={{ height: 28 }} />
                        )}
                      </Stack>
                    </Stack>
                    {away && live && tab === 'activity' && (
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
                  </Stack>
                </Stack>
              </Tabs>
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
              {phone ? (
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
