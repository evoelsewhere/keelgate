'use client';

/** @tier 3 — triggers-scoped. The Triggers page: what starts work, and what arrived. */

import { useCallback, useEffect, useMemo, useState } from 'react';
import { useRouter, useSearchParams } from 'next/navigation';
import {
  Alert,
  Button,
  EmptyState,
  Grid,
  Icon,
  NativeSelect,
  SegmentedControl,
  Stack,
  Text,
} from '@keelgate/hades';
import { createFromWizardDraft } from '../_services/create-from-wizard';
import { useTriggerActions } from './use-trigger-actions';
import { DeleteTriggerDialog } from './delete-trigger-dialog';
import { deleteUnusedSource } from '../_services/delete-unused-source';
import type { TriggerNotice } from './use-trigger-actions';
import { DeliveryDetailPanel, runHrefFor } from './delivery-detail-panel';
import { TriggerWizard } from './trigger-wizard';
import type { TriggerCreateResult, TriggerDraft } from './trigger-wizard';
import { TriggerStatsStrip } from './trigger-stats-strip';
import { TriggerDetailModal } from './trigger-detail-modal';
import { TriggerList } from './trigger-list';
import { DeliveryGrid } from './delivery-grid';
import { PayloadRetention } from './payload-retention';
import { consoleKindOf, runTargets } from '../_types';
import { STATS_RANGE_OPTIONS, needsAttention, statsWindowOf } from '../_types/stats';
import type { StatsRange, TenantStatsRow } from '../_types/stats';
import { useTriggerDeliveries } from './use-trigger-deliveries';
import { useLinkedDelivery } from './use-linked-delivery';
import { useSenderPeople } from './use-sender-people';
import { useStatsRange } from './use-stats-range';
import { useApiHost } from '@keelgate/lib/api-host';
import { INGEST_HOST_FALLBACK } from '../_lib/endpoints';
import type {
  AgentOption,
  ConsoleKind,
  DeliveryRow,
  SourceCategory,
  SourceRow,
  TriggerRow,
} from '../_types';
import { useHasScope, useSession, useTenantLocked } from '../../_components/permissions-provider';
import {
  ManagedInGitCallout,
  PageHeader,
  PermissionHint,
  ScrollRow,
  useIsDesktop,
} from '@keelgate/components';
import { APP_ROUTES, TRIGGER_LINK } from '@keelgate/lib/routing';

interface TriggersPageProps {
  sources: SourceRow[];
  triggers: TriggerRow[];
  /** Null when the API answered without tenant stats. */
  stats: TenantStatsRow | null;
  /** The `?window=` range the server loaded the stats for. */
  range: StatsRange;
  agents: AgentOption[];
  agentsError?: string | null;
  error: string | null;
}

const DELIVERY_STATUS_OPTIONS = [
  // A trigger's own list already says "started" for what the API calls dispatched.
  { value: 'dispatched', label: 'Started' },
  { value: 'verified', label: 'Verified' },
  { value: 'skipped', label: 'Skipped' },
  { value: 'failed', label: 'Failed' },
  // Neither is a fault: one arrived twice, the other arrived while the platform
  // was not listening. Both are outcomes worth filtering to.
  { value: 'duplicate', label: 'Duplicate' },
  { value: 'missed', label: 'Missed' },
];

/** The period the figures and the deliveries cover, as a heading and as the end of a sentence. */
const PERIOD: Record<StatsRange, { label: string; suffix: string }> = {
  '24h': { label: 'Last 24 hours', suffix: ' in the last 24 hours' },
  '7d': { label: 'Last 7 days', suffix: ' in the last 7 days' },
  all: { label: 'All history', suffix: '' },
};

/** The address key that limits the list to what needs attention. */
const ATTENTION = 'attention';
/** The address keys of the other filters: the triggers' kind, and the deliveries' status and person. */
const KIND = 'kind';
const STATUS = 'status';
const PERSON = 'person';

/** The kinds the list can always be narrowed to. An event trigger's is offered once there is one. */
const KIND_OPTIONS: { value: ConsoleKind; label: string }[] = [
  { value: 'webhook', label: 'Webhook' },
  { value: 'chat', label: 'Chat' },
  { value: 'scheduled', label: 'Schedule' },
  { value: 'manual', label: 'Manual' },
];
const EVENT_OPTION = { value: 'event', label: 'Event' } as const;

/** What the address asks for when it is one of the choices; `all` for anything else. */
const choiceIn = (options: { value: string }[], asked: string | null) =>
  options.find((o) => o.value === asked)?.value ?? 'all';

/** Changes some keys of the address and leaves the rest, without a navigation. */
function editAddress(changes: Record<string, string | null>) {
  const params = new URLSearchParams(window.location.search);
  for (const [key, value] of Object.entries(changes)) {
    if (value === null) params.delete(key);
    else params.set(key, value);
  }
  const query = params.toString();
  window.history.replaceState(
    null,
    '',
    query === '' ? APP_ROUTES.triggers : `${APP_ROUTES.triggers}?${query}`,
  );
}

/**
 * A link's keys leave the address once what it opened is closed, so a reload does not reopen it. The
 * page under it stays: a linked delivery closes to the deliveries.
 */
function forgetLinkKeys() {
  const params = new URLSearchParams(window.location.search);
  if (!params.has(TRIGGER_LINK.trigger) && !params.has(TRIGGER_LINK.delivery)) return;
  editAddress({
    [TRIGGER_LINK.trigger]: null,
    [TRIGGER_LINK.delivery]: null,
    ...(params.has(TRIGGER_LINK.delivery) && { [TRIGGER_LINK.tab]: TRIGGER_LINK.deliveriesTab }),
  });
}

export function TriggersPage({
  sources,
  triggers,
  stats,
  range,
  agents,
  agentsError = null,
  error,
}: TriggersPageProps) {
  const router = useRouter();
  const isDesktop = useIsDesktop();
  // One range for the cards, the list's activity column, the Deliveries tab and the open modal.
  const { setRange } = useStatsRange();
  // `?trigger=<id>` opens a trigger's modal, and `?tab=deliveries&delivery=<id>` a delivery's.
  const searchParams = useSearchParams();
  // The top bar goes between the two: the address holds which one is open.
  const showDeliveries =
    searchParams.get(TRIGGER_LINK.tab) === TRIGGER_LINK.deliveriesTab ||
    searchParams.has(TRIGGER_LINK.delivery);
  const askedTrigger = searchParams.get(TRIGGER_LINK.trigger);
  const askedDelivery = searchParams.get(TRIGGER_LINK.delivery);
  const [linkedDelivery, setLinkedDelivery] = useState(askedDelivery);
  const canWrite = useHasScope('triggers:write');
  // A locked tenant takes its triggers and sources from the configuration repository.
  const locked = useTenantLocked();
  const ingestHost = useApiHost() ?? INGEST_HOST_FALLBACK;

  const canRunAgent = useCallback(
    (agentTypeId: string) => agents.some((a) => a.id === agentTypeId && a.canRun),
    [agents],
  );
  const canRunTrigger = (t: TriggerRow | undefined) =>
    t !== undefined && runTargets(t).every(canRunAgent);
  const canRunOwner = (triggerId: string | null) =>
    canRunTrigger(triggers.find((t) => t.id === triggerId));

  const sourceName = useMemo(() => {
    const map = new Map<string, string>();
    for (const s of sources) map.set(s.id, s.name);
    return (id: string) => map.get(id) ?? id;
  }, [sources]);

  const sourceCategory = useMemo(() => {
    const map = new Map<string, SourceCategory>();
    for (const s of sources) map.set(s.id, s.category);
    return (id: string) => map.get(id);
  }, [sources]);

  // ── Modal + dialog state ─────────────────────────────────────────────────────
  const [wizardOpen, setWizardOpen] = useState(false);
  const [modalTrigger, setModalTrigger] = useState<TriggerRow | null>(
    () => triggers.find((t) => t.id === askedTrigger) ?? null,
  );
  // The platform Deliveries tab is not scoped to one trigger, so a row opens
  // its own panel rather than the owning trigger's modal: the question being
  // asked is "what did this delivery do", not "how is that trigger set up".
  const [detailDelivery, setDetailDelivery] = useState<DeliveryRow | null>(null);

  // The address holds every filter, so another period, a reload, back and forward, and a shared
  // link keep them.
  // `?source=<name>` lists only the triggers on that source, as an Integration's page links it.
  const sourceFilter = searchParams.get(TRIGGER_LINK.source);
  const attention = searchParams.get(ATTENTION) === '1';
  const onSource = useMemo(() => {
    const ids = new Set(sources.filter((s) => s.name === sourceFilter).map((s) => s.id));
    return (t: TriggerRow) => sourceFilter === null || ids.has(t.sourceId);
  }, [sources, sourceFilter]);
  const clearSourceFilter = () => editAddress({ [TRIGGER_LINK.source]: null });
  // The figure is over both pages; what it filters is the trigger list.
  const toggleAttention = () =>
    editAddress({ [ATTENTION]: attention ? null : '1', [TRIGGER_LINK.tab]: null });
  const clearFilters = () =>
    editAddress({ [KIND]: null, [TRIGGER_LINK.source]: null, [ATTENTION]: null });

  // Filter by how a trigger starts. Triggers are the front door for starting
  // work, so the kind is the primary way to slice them, and the counts are part
  // of the answer rather than decoration.
  // A chat command is a webhook trigger on a chat source, so it is counted
  // under Chat and never under Webhook.
  const scopedTriggers = useMemo(
    () => triggers.filter((t) => onSource(t) && (!attention || needsAttention(t))),
    [triggers, onSource, attention],
  );
  const kinds = useMemo(
    () =>
      triggers.some((t) => consoleKindOf(t, sourceCategory) === 'event')
        ? [...KIND_OPTIONS, EVENT_OPTION]
        : KIND_OPTIONS,
    [triggers, sourceCategory],
  );
  const kindFilter = choiceIn(kinds, searchParams.get(KIND));
  const kindCount = (kind: ConsoleKind) =>
    scopedTriggers.filter((t) => consoleKindOf(t, sourceCategory) === kind).length;
  const visibleTriggers = useMemo(
    () =>
      kindFilter === 'all'
        ? scopedTriggers
        : scopedTriggers.filter((t) => consoleKindOf(t, sourceCategory) === kindFilter),
    [scopedTriggers, kindFilter, sourceCategory],
  );

  // ── Deliveries: status and person filters ─────────────────────────────────────
  const { user } = useSession();
  const deliveryStatus = choiceIn(DELIVERY_STATUS_OPTIONS, searchParams.get(STATUS));
  // `me` or a person's id; empty for deliveries from anyone. A link can name the viewer by id.
  const askedPerson = searchParams.get(PERSON) ?? '';
  const deliverySender = askedPerson !== '' && askedPerson === user?.sub ? 'me' : askedPerson;
  const feed = useTriggerDeliveries({
    status: deliveryStatus,
    ...(askedPerson !== '' && { senderUser: askedPerson }),
    window: range,
  });
  const people = useSenderPeople(feed.deliveries, user?.sub);
  // A person from the address has no name here until a delivery of theirs is loaded.
  const personUnnamed =
    deliverySender !== '' &&
    deliverySender !== 'me' &&
    !people.some((p) => p.id === deliverySender);

  // A delivery's run has a page only where its trigger runs one agent.
  const deliveryRunHref = useCallback(
    (d: DeliveryRow) =>
      d.runId === null
        ? undefined
        : runHrefFor(triggers.find((t) => t.id === d.triggerId))?.(d.runId),
    [triggers],
  );
  const clearDeliveryFilters = () => editAddress({ [STATUS]: null, [PERSON]: null });

  // A linked delivery is fetched by id, so it opens whatever the page range.
  const linked = useLinkedDelivery(linkedDelivery);
  const shownDelivery = detailDelivery ?? linked.delivery;
  // A link that failed leaves the address, so a reload does not try again.
  const linkedError = linked.error;
  useEffect(() => {
    if (linkedError !== null) forgetLinkKeys();
  }, [linkedError]);

  const forgetLink = useCallback(() => {
    setLinkedDelivery(null);
    forgetLinkKeys();
  }, []);

  const [notice, setNotice] = useState<TriggerNotice | null>(null);

  // The address can change under the open page: Jump to, back and forward.
  const [followed, setFollowed] = useState({ trigger: askedTrigger, delivery: askedDelivery });
  if (followed.trigger !== askedTrigger || followed.delivery !== askedDelivery) {
    setFollowed({ trigger: askedTrigger, delivery: askedDelivery });
    if (followed.trigger !== askedTrigger) {
      setNotice(null);
      setModalTrigger(triggers.find((t) => t.id === askedTrigger) ?? null);
    }
    // A link that failed leaves the address, and what it says stays.
    if (askedDelivery !== null || linkedError === null) setLinkedDelivery(askedDelivery);
    if (askedDelivery !== null) setDetailDelivery(null);
  }

  // Every mutation this page can perform, shared with the agent page's
  // Triggers tab so the two surfaces drive the same modal identically.
  const { retry: reloadFeed } = feed;
  const refresh = useCallback(() => {
    router.refresh();
    reloadFeed();
  }, [router, reloadFeed]);
  const {
    fireManualTrigger,
    rotateSecret,
    saveAttribution,
    toggleTrigger,
    saveTriggerEdit,
    saveMessage,
    redeliver,
    deleteCandidate,
    setDeleteCandidate,
    deleting,
    deleteError,
    confirmDelete,
    closeDeleteDialog,
  } = useTriggerActions({ refresh, notify: setNotice });

  /**
   * Executes the wizard's draft: the source first when one was asked for, then
   * the trigger. The secret only exists when a source was just created, and it
   * is passed straight through to the done screen; nothing stores it.
   */
  const createFromWizard = useCallback(
    async (draft: TriggerDraft): Promise<TriggerCreateResult> => {
      const result = await createFromWizardDraft(draft, { ingestHost });
      if (result.ok || result.createdSource || result.removedSource) router.refresh();
      return result;
    },
    [router, ingestHost],
  );

  const sourceRemoval = useMemo(
    () =>
      canWrite
        ? {
            triggersOn: (sourceId: string) =>
              triggers.filter((t) => t.sourceId === sourceId).map((t) => t.name),
            remove: async (sourceId: string) => {
              const { error: failure } = await deleteUnusedSource(sourceId);
              if (failure === null) router.refresh();
              return failure;
            },
          }
        : undefined,
    [canWrite, triggers, router],
  );

  // What an earlier action said is not about the trigger opened now.
  const openTrigger = (t: TriggerRow) => {
    setNotice(null);
    setModalTrigger(t);
  };

  const closeTrigger = () => {
    setModalTrigger(null);
    forgetLink();
  };

  // Read the open trigger back out of the live list rather than trusting the
  // row captured when the modal opened: saving a setting inside the panel
  // refreshes the page data, and a snapshot would leave the control showing
  // the value it had before the save.
  const modalRow =
    modalTrigger === null ? null : (triggers.find((t) => t.id === modalTrigger.id) ?? modalTrigger);

  const kindOptions = [
    { value: 'all', label: 'All', count: scopedTriggers.length },
    ...kinds.map((k) => ({ ...k, count: kindCount(k.value) })),
  ];

  // A tenant managed in git authors its triggers in the repository, so there is no action.
  const newTrigger = locked ? undefined : (
    <PermissionHint allowed={canWrite} action="create triggers">
      <Button disabled={!canWrite} onClick={() => setWizardOpen(true)}>
        <Icon name="plus" size="xs" />
        New trigger
      </Button>
    </PermissionHint>
  );
  const none = triggers.length === 0;

  return (
    <Stack gap="comfortable">
      <PageHeader
        title={showDeliveries ? 'Deliveries' : 'Triggers'}
        description={
          showDeliveries
            ? 'What arrived for your triggers, and what it started.'
            : 'What starts work: webhooks, chat commands, schedules and manual runs.'
        }
        // With no triggers the empty state offers it; after a failed load nothing does.
        primaryAction={none || error !== null ? undefined : newTrigger}
      />

      {locked && <ManagedInGitCallout subject="Triggers and sources in this tenant" />}
      {linkedError !== null && (
        <Alert variant="error">The linked delivery could not be opened: {linkedError}</Alert>
      )}
      {/* An open trigger's dialog covers the page and says it itself. */}
      {notice && modalRow === null && (
        <Alert variant={notice.ok ? 'info' : 'error'}>{notice.message}</Alert>
      )}

      {error !== null ? (
        // A failed load shows only itself: figures of zero or "no triggers" would not be true.
        <Stack role="alert">
          <EmptyState
            icon="triangle-alert"
            title="Triggers did not load"
            description={error}
            action={
              <Button variant="outline" onClick={() => router.refresh()}>
                Try again
              </Button>
            }
          />
        </Stack>
      ) : (
        /* Sources are not a headline surface: a webhook source is created
           inside the New Trigger flow and managed from its trigger's modal,
           so the page stays about what starts work. */
        <>
          {(!none || showDeliveries) && (
            <Stack gap="comfortable">
              <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
                <Text size="caption" color="muted">
                  {PERIOD[range].label}
                </Text>
                <SegmentedControl
                  aria-label="Period"
                  value={range}
                  onChange={setRange}
                  options={STATS_RANGE_OPTIONS}
                />
              </Stack>
              {!none && (
                <TriggerStatsStrip
                  triggers={triggers}
                  stats={stats}
                  range={range}
                  attention={attention}
                  onToggleAttention={toggleAttention}
                />
              )}
            </Stack>
          )}

          {!showDeliveries &&
            (none ? (
              <EmptyState
                icon="zap"
                title="No triggers yet"
                description="A trigger starts an agent when something happens: a webhook, a chat message or a time."
                action={newTrigger}
              />
            ) : (
              <TriggerList
                quickFilters={
                  <Stack direction="horizontal" align="center" gap="snug" wrap minWidth="none">
                    {sourceFilter !== null && (
                      // The one-column Grid lets a long source name shrink to an ellipsis.
                      <Grid>
                        <Button
                          variant="accent-outline"
                          size={isDesktop ? 'sm' : 'lg'}
                          onClick={clearSourceFilter}
                          aria-label="Clear source filter"
                          title={sourceFilter}
                        >
                          <Text
                            as="span"
                            size="supporting"
                            weight="emphasis"
                            color="accent"
                            truncate
                          >
                            Source {sourceFilter}
                          </Text>
                          <Icon name="close" size="2xs" />
                        </Button>
                      </Grid>
                    )}
                    <ScrollRow>
                      <SegmentedControl
                        aria-label="Filter triggers by kind"
                        value={kindFilter}
                        onChange={(v) => editAddress({ [KIND]: v === 'all' ? null : v })}
                        options={kindOptions}
                      />
                    </ScrollRow>
                  </Stack>
                }
                resetKey={`${kindFilter}/${sourceFilter ?? ''}/${attention}`}
                filtered={kindFilter !== 'all' || sourceFilter !== null || attention}
                onClearFilters={clearFilters}
                window={statsWindowOf(range)}
                triggers={visibleTriggers}
                sourceName={sourceName}
                sourceCategory={sourceCategory}
                onOpen={openTrigger}
                onToggle={(t) => void toggleTrigger(t, !t.enabled)}
                canRunAgent={canRunAgent}
                emptyMessage="No triggers yet"
              />
            ))}

          {showDeliveries && (
            <>
              <DeliveryGrid
                quickFilters={
                  <Stack
                    direction={{ base: 'vertical', md: 'horizontal' }}
                    align="stretch"
                    gap="snug"
                    maxWidth="full"
                  >
                    {/* Each in a box of its own, so that it is as wide as its longest choice. */}
                    <Stack>
                      <NativeSelect
                        aria-label="Filter deliveries by status"
                        value={deliveryStatus}
                        onChange={(e) =>
                          editAddress({
                            [STATUS]: e.target.value === 'all' ? null : e.target.value,
                          })
                        }
                      >
                        <option value="all">All statuses</option>
                        {DELIVERY_STATUS_OPTIONS.map((o) => (
                          <option key={o.value} value={o.value}>
                            {o.label}
                          </option>
                        ))}
                      </NativeSelect>
                    </Stack>
                    <Stack>
                      <NativeSelect
                        aria-label="Filter deliveries by person"
                        value={deliverySender}
                        onChange={(e) => editAddress({ [PERSON]: e.target.value || null })}
                      >
                        <option value="">From anyone</option>
                        <option value="me">From me</option>
                        {personUnnamed && <option value={deliverySender}>From this person</option>}
                        {people.map((p) => (
                          <option key={p.id} value={p.id}>
                            From {p.name}
                          </option>
                        ))}
                      </NativeSelect>
                    </Stack>
                  </Stack>
                }
                resetKey={`${deliveryStatus}/${deliverySender}/${range}`}
                deliveries={feed.deliveries}
                paging={feed}
                sourceName={sourceName}
                onOpen={setDetailDelivery}
                runHref={deliveryRunHref}
                filtered={deliveryStatus !== 'all' || deliverySender !== ''}
                onClearFilters={clearDeliveryFilters}
                emptyMessage={
                  deliverySender !== ''
                    ? `No deliveries from this person${PERIOD[range].suffix}.`
                    : deliveryStatus === 'all'
                      ? `No deliveries${PERIOD[range].suffix}.`
                      : `No ${DELIVERY_STATUS_OPTIONS.find((o) => o.value === deliveryStatus)?.label.toLowerCase() ?? deliveryStatus} deliveries${PERIOD[range].suffix}.`
                }
              />
              {canWrite && (
                <Stack paddingTop="comfortable">
                  <PayloadRetention />
                </Stack>
              )}
            </>
          )}
        </>
      )}

      {/* One delivery's payload and outcome. Opening the trigger swaps the
          panel for the owning trigger's modal. */}
      {shownDelivery !== null && (
        <DeliveryDetailPanel
          delivery={shownDelivery}
          sourceName={sourceName}
          onClose={() => {
            setDetailDelivery(null);
            forgetLink();
          }}
          onRedeliver={redeliver}
          redeliverAllowed={canRunOwner(shownDelivery.triggerId)}
          mayWriteTrigger={triggers.find((t) => t.id === shownDelivery.triggerId)?.canEdit ?? false}
          agents={agents}
          runHref={runHrefFor(triggers.find((t) => t.id === shownDelivery.triggerId))}
          onOpenTrigger={(triggerId) => {
            const owner = triggers.find((t) => t.id === triggerId);
            setDetailDelivery(null);
            forgetLink();
            if (owner !== undefined) openTrigger(owner);
          }}
        />
      )}

      {/* Modals */}
      <TriggerDetailModal
        trigger={modalRow}
        canRunAgent={modalRow !== null && canRunTrigger(modalRow)}
        sources={sources}
        ingestHost={ingestHost}
        onClose={closeTrigger}
        onToggleEnabled={toggleTrigger}
        onDelete={(t) => {
          closeTrigger();
          setDeleteCandidate(t);
        }}
        onEdit={saveTriggerEdit}
        onSaveMessage={saveMessage}
        onRedeliver={redeliver}
        onRotateSecret={rotateSecret}
        onSaveAttribution={saveAttribution}
        onFire={fireManualTrigger}
        notice={notice}
        agents={agents}
        window={range}
      />

      {/* One modal owns the whole creation flow: kind picker, the kind's own
          steps from the registry, the shared steps, and the success screen. */}
      {wizardOpen && (
        <TriggerWizard
          agents={agents}
          agentsError={agentsError}
          sources={sources}
          ingestHost={ingestHost}
          allowRouting
          onCreate={createFromWizard}
          sourceRemoval={sourceRemoval}
          onClose={() => setWizardOpen(false)}
        />
      )}

      {/* Delete confirmations */}
      <DeleteTriggerDialog
        trigger={deleteCandidate}
        sources={sources}
        description={`Permanently delete "${deleteCandidate?.name ?? ''}"? It will stop firing runs.`}
        confirming={deleting}
        error={deleteError}
        onConfirm={(source) => void confirmDelete(source)}
        onClose={closeDeleteDialog}
      />
    </Stack>
  );
}
