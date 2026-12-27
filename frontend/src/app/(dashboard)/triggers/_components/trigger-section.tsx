'use client';

/**
 * @tier 3: triggers-owned, with two consumers in other areas: the Triggers tab of an agent and that of a factory. Some of the
 * tenant's triggers with everything the Triggers page does with them: the same list, dialogs, actions and API calls, so that
 * the surfaces cannot drift. A caller says which triggers, and in what words.
 */

import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Alert,
  Button,
  Card,
  CardContent,
  EmptyState,
  Heading,
  Icon,
  SegmentedControl,
  Skeleton,
  Stack,
  Text,
} from '@keelgate/hades';
import { ManagedInGitCallout, PermissionHint } from '@keelgate/components';
import { useApiHost } from '@keelgate/lib/api-host';
import type { TriggerStatsWindow } from '@keelgate/shared/api';
import { useHasScope, useTenantLocked } from '../../_components/permissions-provider';
import { INGEST_HOST_FALLBACK } from '../_lib/endpoints';
import { createFromWizardDraft } from '../_services/create-from-wizard';
import { listSources, listTriggers } from '../_services/triggers-api';
import { runTargets, toSourceRow, toTriggerRow } from '../_types';
import type { DeliveryRow, SourceRow, TargetPatch, TriggerRow } from '../_types';
import { STATS_RANGE_OPTIONS, statsWindowOf } from '../_types/stats';
import type { StatsRange } from '../_types/stats';
import { DeleteTriggerDialog } from './delete-trigger-dialog';
import { DeliveryDetailPanel, runHrefFor } from './delivery-detail-panel';
import { DeliveryGrid } from './delivery-grid';
import { TriggerDetailModal } from './trigger-detail-modal';
import { TriggerList } from './trigger-list';
import { TriggerWizard } from './trigger-wizard';
import type { TriggerCreateResult, TriggerDraft, TriggerWizardAgent } from './trigger-wizard';
import { useStatsRange } from './use-stats-range';
import { useTriggerActions } from './use-trigger-actions';
import type { TriggerNotice } from './use-trigger-actions';
import { useTriggerDeliveries } from './use-trigger-deliveries';

/** The range in words, above the list it covers. */
const RANGE_TEXT: Record<StatsRange, string> = {
  '24h': 'Last 24 hours',
  '7d': 'Last 7 days',
  all: 'All time',
};

/** What the section calls the triggers it shows. */
export interface TriggerSectionWords {
  /** Heads the empty section, and the sentence below it. */
  none: string;
  noneHint: string;
  /** The end of "It will stop firing runs". */
  deleteNote: string;
}

export interface TriggerSectionProps {
  /** Only the triggers that start this agent, with their recent deliveries. */
  agentTypeId?: string;
  /** Only the triggers with these ids. */
  only?: ReadonlySet<string>;
  /** Leaves out which triggers are managed in git, where all of them come from one repository. */
  hideOrigin?: boolean;
  /** The agents a trigger can name, by which the list and the dialogs show them. */
  agents: TriggerWizardAgent[];
  canRunAgent: (agentTypeId: string) => boolean;
  /** The agents a new trigger may start. Without it none can be made here. */
  createFor?: TriggerWizardAgent[];
  /** The caller may make triggers here, though not everywhere. */
  mayCreate?: boolean;
  /** The factory a new trigger is made in, where a model may choose among its agents. */
  factoryId?: string;
  words: TriggerSectionWords;
  /** Says what to tell the person when an edit takes the trigger out of this list, else null. */
  leaves?: (trigger: TriggerRow, target: TargetPatch) => string | null;
  /** Called after a change, for what the caller shows of the same triggers. */
  onChanged?: () => void;
}

export function TriggerSection({
  agentTypeId,
  only,
  hideOrigin = false,
  agents,
  canRunAgent,
  createFor,
  mayCreate = false,
  factoryId,
  words,
  leaves,
  onChanged,
}: TriggerSectionProps) {
  const ingestHost = useApiHost() ?? INGEST_HOST_FALLBACK;

  const [sources, setSources] = useState<SourceRow[]>([]);
  const [read, setRead] = useState<TriggerRow[]>([]);
  // The window the listed triggers' stats cover; null until the first list lands.
  const [loadedWindow, setLoadedWindow] = useState<TriggerStatsWindow | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);

  const [wizardOpen, setWizardOpen] = useState(false);
  const writesAll = useHasScope('triggers:write');
  const canWrite = writesAll || mayCreate;
  const locked = useTenantLocked();
  const [notice, setNotice] = useState<TriggerNotice | null>(null);
  const [modalTrigger, setModalTrigger] = useState<TriggerRow | null>(null);
  const [detailDelivery, setDetailDelivery] = useState<DeliveryRow | null>(null);

  // One range for the list's activity column, the deliveries and the open modal.
  const { range, setRange } = useStatsRange();
  const statsWindow = statsWindowOf(range);
  // The list shows a placeholder until the range's stats land. A reload after an
  // action keeps the lists on screen.
  const loading = loadedWindow !== statsWindow;
  const triggers = useMemo(() => (only ? read.filter((t) => only.has(t.id)) : read), [read, only]);

  // The sources only name what the triggers list shows. Their failure does not block the section.
  const loadSources = useCallback(() => {
    void listSources().then((src) => setSources(src.sources.map(toSourceRow)));
  }, []);

  // Only the newest request lands.
  const latest = useRef(0);
  const loadTriggers = useCallback(() => {
    const mine = ++latest.current;
    void listTriggers({ ...(agentTypeId && { agentTypeId }), window: statsWindow }).then((trg) => {
      if (mine !== latest.current) return;
      setRead(trg.triggers.map(toTriggerRow));
      setLoadError(trg.error);
      setLoadedWindow(statsWindow);
    });
  }, [agentTypeId, statsWindow]);

  useEffect(() => loadSources(), [loadSources]);
  useEffect(() => loadTriggers(), [loadTriggers]);
  const load = useCallback(() => {
    loadSources();
    loadTriggers();
  }, [loadSources, loadTriggers]);

  // The deliveries in the range that reached this agent's triggers, paged from the server.
  const feed = useTriggerDeliveries(agentTypeId ? { agentTypeId, window: range } : null);
  const { retry: reloadFeed } = feed;
  const refresh = useCallback(() => {
    load();
    reloadFeed();
    onChanged?.();
  }, [load, reloadFeed, onChanged]);

  // The same actions the platform Triggers page performs, refreshing this
  // section's lists and raising notices on its own Alert.
  const {
    rotateSecret,
    saveAttribution,
    toggleTrigger,
    saveTriggerEdit,
    saveMessage,
    redeliver,
    fireManualTrigger,
    deleteCandidate,
    setDeleteCandidate,
    deleting,
    deleteError,
    confirmDelete,
    closeDeleteDialog,
  } = useTriggerActions({ refresh, notify: setNotice });

  const sourceName = useMemo(() => {
    const map = new Map(sources.map((s) => [s.id, s.name]));
    return (id: string) => map.get(id) ?? id;
  }, [sources]);

  const sourceCategory = useMemo(() => {
    const map = new Map(sources.map((s) => [s.id, s.category]));
    return (id: string) => map.get(id);
  }, [sources]);

  /** Creates from the wizard's draft as the Triggers page does, then reloads the lists. */
  const create = useCallback(
    async (draft: TriggerDraft): Promise<TriggerCreateResult> => {
      const result = await createFromWizardDraft(draft, { ingestHost });
      if (result.ok || result.createdSource || result.removedSource) load();
      return result;
    },
    [ingestHost, load],
  );

  // What an earlier action said is not about the trigger opened now.
  const openTrigger = (t: TriggerRow) => {
    setNotice(null);
    setModalTrigger(t);
  };

  // Read the open trigger back out of the live list rather than trusting the
  // row captured when the modal opened: saving a setting inside the panel
  // reloads the lists, and a snapshot would show the value it had before.
  const modalRow =
    modalTrigger === null ? null : (triggers.find((t) => t.id === modalTrigger.id) ?? modalTrigger);

  // A routed trigger needs run authority on every candidate, not only one.
  const canRunTrigger = (t: TriggerRow | null | undefined) =>
    t != null && runTargets(t).every(canRunAgent);

  const createButton =
    locked || !createFor ? undefined : (
      <PermissionHint allowed={canWrite} action="create triggers">
        <Button
          variant="outline"
          size="sm"
          disabled={!canWrite}
          onClick={() => setWizardOpen(true)}
        >
          <Icon name="plus" size="xs" />
          New trigger
        </Button>
      </PermissionHint>
    );

  // A period over nothing says nothing: it goes once the agent is known to have no triggers.
  const showPeriod = loadedWindow === null || triggers.length > 0 || feed.deliveries.length > 0;

  return (
    <Stack gap="comfortable">
      {locked && <ManagedInGitCallout subject="Triggers in this tenant" />}
      {/* An open trigger's dialog covers the page and says it itself. */}
      {notice && modalRow === null && (
        <Alert variant={notice.ok ? 'info' : 'error'}>{notice.message}</Alert>
      )}

      {showPeriod && (
        <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
          <Text size="supporting" weight="emphasis">
            {RANGE_TEXT[range]}
          </Text>
          <SegmentedControl
            aria-label="Period"
            value={range}
            onChange={setRange}
            options={STATS_RANGE_OPTIONS}
          />
        </Stack>
      )}

      {loading ? (
        <TriggerListSkeleton />
      ) : loadError ? (
        <Stack role="alert">
          <EmptyState
            icon="triangle-alert"
            title="Triggers did not load"
            description={loadError}
            action={
              <Button variant="outline" size="sm" onClick={load}>
                Try again
              </Button>
            }
          />
        </Stack>
      ) : triggers.length === 0 ? (
        <EmptyState
          icon="zap"
          title={words.none}
          description={words.noneHint}
          action={createButton}
        />
      ) : (
        <TriggerList
          triggers={triggers}
          sourceName={sourceName}
          sourceCategory={sourceCategory}
          onOpen={openTrigger}
          onToggle={(t) => void toggleTrigger(t, !t.enabled)}
          canRunAgent={canRunAgent}
          emptyMessage={words.none}
          hideAgent={agentTypeId !== undefined}
          hideOrigin={hideOrigin}
          window={statsWindow}
          toolbarActions={createButton}
        />
      )}

      {feed.deliveries.length > 0 && (
        <Stack gap="snug">
          <Heading variant="section">Recent deliveries</Heading>
          <DeliveryGrid
            resetKey={range}
            deliveries={feed.deliveries}
            paging={feed}
            sourceName={sourceName}
            onOpen={setDetailDelivery}
            emptyMessage="No deliveries for this agent yet."
          />
        </Stack>
      )}

      {/* The Triggers page's own modal, so configuring a trigger here is the
          same surface, byte for byte, as configuring it there. */}
      <TriggerDetailModal
        trigger={modalRow}
        canRunAgent={canRunTrigger(modalRow)}
        sources={sources}
        ingestHost={ingestHost}
        onClose={() => setModalTrigger(null)}
        onToggleEnabled={toggleTrigger}
        onDelete={(t) => {
          setModalTrigger(null);
          setDeleteCandidate(t);
        }}
        onEdit={async (t, patch) => {
          const failure = await saveTriggerEdit(t, patch);
          // A trigger that is no longer one of these leaves the list, so its panel closes.
          const farewell =
            failure === null && patch.target !== undefined ? leaves?.(t, patch.target) : null;
          if (farewell) {
            setModalTrigger(null);
            setNotice({ ok: true, message: farewell });
          }
          return failure;
        }}
        onSaveMessage={saveMessage}
        onRedeliver={redeliver}
        onRotateSecret={rotateSecret}
        onSaveAttribution={saveAttribution}
        onFire={fireManualTrigger}
        notice={notice}
        agents={agents}
        window={range}
      />

      {detailDelivery !== null && (
        <DeliveryDetailPanel
          delivery={detailDelivery}
          onClose={() => setDetailDelivery(null)}
          onRedeliver={redeliver}
          redeliverAllowed={canRunTrigger(triggers.find((t) => t.id === detailDelivery.triggerId))}
          mayWriteTrigger={
            triggers.find((t) => t.id === detailDelivery.triggerId)?.canEdit ?? false
          }
          agents={agents}
          runHref={runHrefFor(triggers.find((t) => t.id === detailDelivery.triggerId))}
          onOpenTrigger={(triggerId) => {
            const owner = triggers.find((t) => t.id === triggerId);
            setDetailDelivery(null);
            if (owner !== undefined) openTrigger(owner);
          }}
        />
      )}

      {wizardOpen && createFor && (
        <TriggerWizard
          agents={createFor}
          allowNewSource={writesAll}
          {...(factoryId && { factoryId, allowRouting: true })}
          sources={sources}
          ingestHost={ingestHost}
          onCreate={create}
          onClose={() => {
            setWizardOpen(false);
            refresh();
          }}
        />
      )}

      <DeleteTriggerDialog
        trigger={deleteCandidate}
        sources={sources}
        description={`Permanently delete "${deleteCandidate?.name ?? ''}"? It will stop firing runs${words.deleteNote}.`}
        confirming={deleting}
        error={deleteError}
        onConfirm={(source) => void confirmDelete(source)}
        onClose={closeDeleteDialog}
      />
    </Stack>
  );
}

/**
 * Stands in for the trigger list during the first load only, so the tab never
 * sits blank under its header. Later reloads keep the lists on screen.
 */
function TriggerListSkeleton() {
  return (
    <Card column aria-busy="true">
      <CardContent padded>
        <Stack gap="snug" role="status" aria-label="Loading triggers">
          {Array.from({ length: 3 }).map((_, i) => (
            <Stack key={i} direction="horizontal" align="center" gap="comfortable">
              <Skeleton shape="line" width="quarter" size="sm" />
              <Skeleton shape="line" width="half" size="sm" />
              <Skeleton shape="line" width="quarter" size="sm" />
            </Stack>
          ))}
        </Stack>
      </CardContent>
    </Card>
  );
}
