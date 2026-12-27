'use client';

/**
 * @tier 3: factories-scoped. The events that reached the triggers of a factory, or of one of its steps: the list and the panel
 * of the Triggers page, with its filters.
 */

import { useEffect, useMemo, useState } from 'react';
import { Alert, EmptyState, NativeSelect, SegmentedControl, Stack, Text } from '@keelgate/hades';
import { ScrollRow, useIsWide } from '@keelgate/components';
import type { Factory } from '@keelgate/shared/api';
import { useHasScopeWithin, useSession } from '../../../_components/permissions-provider';
import { toAgentTypeRow } from '../../../agents/_types';
import {
  DeliveryDetailPanel,
  runHrefFor,
} from '../../../triggers/_components/delivery-detail-panel';
import { DeliveryGrid } from '../../../triggers/_components/delivery-grid';
import { TRIGGER_STATUS_OPTIONS } from '../../../triggers/_components/delivery-list';
import { useSenderPeople } from '../../../triggers/_components/use-sender-people';
import { useTriggerActions } from '../../../triggers/_components/use-trigger-actions';
import type { TriggerNotice } from '../../../triggers/_components/use-trigger-actions';
import { useTriggerDeliveries } from '../../../triggers/_components/use-trigger-deliveries';
import { listSources } from '../../../triggers/_services/triggers-api';
import { runTargets, type DeliveryRow } from '../../../triggers/_types';
import { STATS_RANGE_OPTIONS, parseStatsRange, rangeSuffix } from '../../../triggers/_types/stats';
import type { StatsRange } from '../../../triggers/_types/stats';
import type { FactoryParts, FlowModel } from '../../_lib/flow-model';
import { factoryTriggers } from '../../_lib/factory-words';

export interface DeliveriesTabProps {
  factory: Factory;
  parts: FactoryParts;
  model: FlowModel;
  /** The step whose triggers count, null for the whole factory. */
  step: string | null;
  onStep: (step: string | null) => void;
  /** A delivery was sent again, which the figures of the factory show too. */
  onChanged: () => void;
}

export function DeliveriesTab(props: DeliveriesTabProps) {
  const allowed = useHasScopeWithin('triggers:read');
  if (!allowed) {
    return (
      <EmptyState
        icon="zap"
        title="You may not see triggers"
        description="Ask an admin for access to this factory."
      />
    );
  }
  return <Deliveries {...props} />;
}

function Deliveries({ factory, parts, model, step, onStep, onChanged }: DeliveriesTabProps) {
  const [range, setRange] = useState<StatsRange>('7d');
  const [status, setStatus] = useState('all');
  /** `me` or a person's id, "" for anyone. */
  const [person, setPerson] = useState('');
  const [open, setOpen] = useState<DeliveryRow | null>(null);
  const [notice, setNotice] = useState<TriggerNotice | null>(null);
  const { user } = useSession();
  const wide = useIsWide();
  const [sources, setSources] = useState<ReadonlyMap<string, string>>(new Map());
  useEffect(() => {
    let mounted = true;
    void listSources().then((res) => {
      if (mounted) setSources(new Map(res.sources.map((s) => [s.id, s.name])));
    });
    return () => {
      mounted = false;
    };
  }, []);

  const triggers = useMemo(
    () => factoryTriggers(factory, parts.triggers),
    [factory, parts.triggers],
  );
  const steps = model.nodes.filter((n) => n.triggers.some((t) => t.trigger));
  const chosen = steps.find((n) => n.id === step);
  const ids = chosen
    ? chosen.triggers.flatMap((t) => (t.trigger ? [t.trigger.id] : []))
    : triggers.map((t) => t.id);

  const feed = useTriggerDeliveries({
    triggerId: ids,
    status,
    ...(person && { senderUser: person }),
    window: range,
  });
  const people = useSenderPeople(feed.deliveries, user?.sub);
  const { redeliver } = useTriggerActions({
    refresh: () => {
      void feed.reload();
      onChanged();
    },
    notify: setNotice,
  });

  const agents = useMemo(() => (parts.agents ?? []).map(toAgentTypeRow), [parts.agents]);
  const owner = (id: string | null) => triggers.find((t) => t.id === id);
  const mayRun = (id: string | null) => {
    const trigger = owner(id);
    return (
      trigger !== undefined &&
      runTargets(trigger).every((target) => agents.some((a) => a.id === target && a.canRun))
    );
  };
  const filtered = status !== 'all' || person !== '' || chosen !== undefined;

  if (triggers.length === 0) {
    return (
      <EmptyState
        icon="zap"
        title="No triggers yet"
        description="What reaches a trigger of this factory shows here."
      />
    );
  }
  return (
    <Stack gap="comfortable">
      {notice && open === null && (
        <Alert variant={notice.ok ? 'info' : 'error'}>{notice.message}</Alert>
      )}
      <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
        <Text size="supporting" color="muted">
          What reached {chosen ? `the triggers of ${chosen.title}` : 'the triggers of this factory'}
          {rangeSuffix(range)}
        </Text>
        <SegmentedControl
          aria-label="Period"
          value={range}
          onChange={(next) => setRange(parseStatsRange(next))}
          options={STATS_RANGE_OPTIONS}
        />
      </Stack>
      <DeliveryGrid
        quickFilters={
          // On a phone the three are wider than the screen, and the row scrolls.
          <ScrollRow>
            <Stack direction="horizontal" gap="snug" style={{ width: 'max-content' }}>
              {/* Each in a box of its own, so that it is as wide as its longest choice. */}
              {steps.length > 0 && (
                // On a phone short enough that the last of them looks in from the edge.
                <Stack {...(!wide && { style: { maxWidth: 150 } })}>
                  <NativeSelect
                    aria-label="Filter deliveries by step"
                    value={chosen?.id ?? ''}
                    onChange={(e) => onStep(e.target.value || null)}
                  >
                    <option value="">Every step</option>
                    {steps.map((n) => (
                      <option key={n.id} value={n.id}>
                        {n.title}
                      </option>
                    ))}
                  </NativeSelect>
                </Stack>
              )}
              <Stack>
                <NativeSelect
                  aria-label="Filter deliveries by status"
                  value={status}
                  onChange={(e) => setStatus(e.target.value)}
                >
                  {TRIGGER_STATUS_OPTIONS.map((o) => (
                    <option key={o.value} value={o.value}>
                      {o.value === 'all' ? 'All statuses' : o.label}
                    </option>
                  ))}
                </NativeSelect>
              </Stack>
              <Stack>
                <NativeSelect
                  aria-label="Filter deliveries by person"
                  value={person}
                  onChange={(e) => setPerson(e.target.value)}
                >
                  <option value="">From anyone</option>
                  <option value="me">From me</option>
                  {people.map((p) => (
                    <option key={p.id} value={p.id}>
                      From {p.name}
                    </option>
                  ))}
                </NativeSelect>
              </Stack>
            </Stack>
          </ScrollRow>
        }
        resetKey={`${chosen?.id ?? ''}/${status}/${person}/${range}`}
        deliveries={feed.deliveries}
        paging={feed}
        sourceName={(id) => sources.get(id) ?? id}
        onOpen={setOpen}
        runHref={(d) => (d.runId === null ? undefined : runHrefFor(owner(d.triggerId))?.(d.runId))}
        filtered={filtered}
        onClearFilters={() => {
          setStatus('all');
          setPerson('');
          onStep(null);
        }}
        emptyMessage={`No deliveries${rangeSuffix(range)}.`}
      />
      {open && (
        <DeliveryDetailPanel
          delivery={open}
          onClose={() => setOpen(null)}
          onRedeliver={redeliver}
          sourceName={(id) => sources.get(id) ?? id}
          redeliverAllowed={mayRun(open.triggerId)}
          mayWriteTrigger={owner(open.triggerId)?.canEdit ?? false}
          agents={agents}
          runHref={runHrefFor(owner(open.triggerId))}
        />
      )}
    </Stack>
  );
}
