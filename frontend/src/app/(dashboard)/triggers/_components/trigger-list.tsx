'use client';

/**
 * @tier 3 — triggers-owned, with two feature-area consumers: the Triggers page
 * and the agent detail page (`agents/[slug]/_components/agent-triggers-tab.tsx`).
 * Stays Tier 3 deliberately: every column renders the Triggers vocabulary
 * (kinds, trigger stats, admission state) that promotion would drag into
 * `src/components/`.
 *
 * The trigger list: one row per way work starts, with its state in words. A table where the columns
 * fit (see `useIsWide`), rows in one card below. Triggers that need attention come first.
 */

import { useMemo } from 'react';
import {
  DataTable,
  Icon,
  IconTile,
  Sparkline,
  Stack,
  StatusDot,
  Text,
  Toggle,
} from '@keelgate/hades';
import type { DataTableColumn } from '@keelgate/hades';
import { consoleKindOf, KIND_ICON, relativeTime, runTargets, triggerToggleOpen } from '../_types';
import type { ConsoleKind, SourceCategory, TriggerRow } from '../_types';
import { chatEventLabel } from '../_lib/chat';
import { messageDestination } from './message-target';
import { DEFAULT_PAGE_SIZE, PAGE_SIZES } from '@keelgate/lib/pagination';
import { plural } from '@keelgate/utils';
import { firedPerBucket, needsAttention } from '../_types/stats';
import { triggerState } from '../_types/trigger-state';
import type { TriggerState } from '../_types/trigger-state';
import type { TriggerStatsWindow } from '@keelgate/shared/api';
import { useHasScope, useTenantLocked } from '../../_components/permissions-provider';
import {
  AgentAvatar,
  ManagedInGitBadge,
  PermissionHint,
  RecordCard,
  TimeAgo,
} from '@keelgate/components';
import { RecordCardView } from './record-card-view';
import { useIsWide } from './use-is-wide';

// ── View-model type ───────────────────────────────────────────────────────────

/**
 * TriggerRow extended with display-specific derivations pre-computed once in
 * useMemo. Multiple cells reference the same values (failures, activity) — the
 * view model ensures they are computed once, not once per cell.
 */
interface TriggerDisplayRow extends TriggerRow {
  /** Failures in the window. */
  failures: number;
  /** Started and failed per bucket for the sparkline; declined deliveries are not drawn. */
  activity: number[];
  /** Whether any activity exists (sparkline vs. dash). */
  hasActivity: boolean;
  /** ISO timestamp of the newest delivery the trigger attempted a run for, or null. */
  lastFiredAt: string | null;
  /** Fires-on label (schedule expression, "on demand", event type, etc). */
  firesOnLabel: string;
  /** Chat command for a webhook trigger on a chat source, else the stored kind. */
  consoleKind: ConsoleKind;
  /** The one word the trigger is in. */
  state: TriggerState;
  /** Its row says that it is managed in git. */
  saysOrigin: boolean;
}

/** What this trigger fires on, in its own vocabulary. */
function firesOn(t: TriggerRow, kind: ConsoleKind): string {
  switch (kind) {
    case 'chat':
      return t.eventType ? chatEventLabel(t.eventType) : 'no event type (never fires)';
    case 'scheduled':
      return t.scheduleConfig?.cronExpression ?? 'schedule';
    case 'manual':
      return 'on demand';
    default:
      return t.eventType || 'no event type (never fires)';
  }
}

/** The line under a trigger's name: where it listens, or what it posts to. */
function triggerSubtitle(row: TriggerDisplayRow, sourceName: (id: string) => string): string {
  if (row.sourceMissing) return 'No source';
  if (row.kind === 'webhook') return sourceName(row.sourceId);
  if (row.kind === 'scheduled') return row.scheduleConfig?.timezone ?? 'schedule';
  return `POST /api/v1/trigger-fires/${row.id}`;
}

/** Who the trigger starts, a routed set of agents or one agent's slug, or where its message goes. */
function targetLabel(row: TriggerRow): string {
  if (row.message) return messageDestination(row.message);
  return row.routing !== null
    ? plural(row.routing.candidates.length, 'agent', 'agents')
    : row.agentSlug;
}

/** The trigger's state as a dot and a word; the tooltip says what the word leaves out. */
function StateLabel({ state }: { state: TriggerState }) {
  return (
    <Stack direction="horizontal" align="center" gap="snug" minWidth="none" title={state.detail}>
      <StatusDot status={state.tone} size="sm" aria-hidden />
      <Text as="span" size="supporting">
        {state.label}
      </Text>
    </Stack>
  );
}

/** What the trigger starts on: an event type or a cron expression in mono, else words. */
function StartsOn({ row, size }: { row: TriggerDisplayRow; size: 'supporting' | 'caption' }) {
  const mono =
    row.consoleKind === 'scheduled'
      ? row.scheduleConfig !== undefined
      : (row.consoleKind === 'webhook' || row.consoleKind === 'event') && row.eventType !== '';
  return (
    <Text as="span" size={size} mono={mono} truncate title={row.firesOnLabel}>
      {row.firesOnLabel}
    </Text>
  );
}

/** Who the trigger starts: a routed set of agents, or one agent. */
function Target({ row, size }: { row: TriggerRow; size: 'supporting' | 'caption' }) {
  return (
    <Stack direction="horizontal" gap="snug" align="center" minWidth="none">
      {row.message ? (
        <Icon name="send" size="2xs" color="subtle" />
      ) : row.routing !== null ? (
        <Icon name="route" size="2xs" color="subtle" />
      ) : (
        <AgentAvatar slug={row.agentSlug} size={20} />
      )}
      <Text
        as="span"
        size={size}
        truncate
        title={row.routing ? `Routed among ${targetLabel(row)}` : targetLabel(row)}
      >
        {targetLabel(row)}
      </Text>
    </Stack>
  );
}

/** The on or off switch. A click or key on it is its own, not the row's. */
function EnabledSwitch({
  row,
  rules,
  onToggle,
}: {
  row: TriggerRow;
  rules: ToggleRules;
  onToggle: (t: TriggerRow) => void;
}) {
  const state = toggleState(row, rules);
  return (
    <Stack
      direction="horizontal"
      justify="end"
      onClick={(e) => e.stopPropagation()}
      onKeyDown={(e) => e.stopPropagation()}
    >
      <PermissionHint allowed={state.allowed} action={state.action}>
        <Toggle
          checked={row.enabled}
          onChange={() => onToggle(row)}
          disabled={state.disabled}
          aria-label={`${row.enabled ? 'Disable' : 'Enable'} ${row.name}`}
        />
      </PermissionHint>
    </Stack>
  );
}

/** What switching a trigger on or off needs: write access, run authority, and an open switch. */
export interface ToggleRules {
  /** The caller may switch every trigger. Below that the API says it of each. */
  canWrite: boolean;
  canRunAgent: (agentTypeId: string) => boolean;
  tenantLocked: boolean;
}

/** Whether the caller may switch the trigger now, and what they lack when they may not. */
export function toggleState(row: TriggerRow, rules: ToggleRules) {
  // Turning a trigger on or off also needs run authority on every agent it can start.
  const runs = runTargets(row).every(rules.canRunAgent);
  const may = rules.canWrite || row.canSwitch;
  return {
    allowed: may && runs,
    disabled: !may || !runs || !triggerToggleOpen(row, rules.tenantLocked),
    action: may ? "run this trigger's agent" : 'turn triggers on or off',
  };
}

// ── Column definitions ────────────────────────────────────────────────────────

function makeColumns(
  sourceName: (id: string) => string,
  onToggle: (t: TriggerRow) => void,
  rules: ToggleRules,
  range: TriggerStatsWindow,
): DataTableColumn<TriggerDisplayRow>[] {
  return [
    {
      id: 'trigger',
      header: 'Trigger',
      gridWidth: 'minmax(0, 1.4fr)',
      minWidth: '13rem',
      locked: true,
      sortable: true,
      sortAccessor: (row) => row.name,
      cell: (row) => (
        <Stack direction="horizontal" gap="cozy" align="center" minWidth="none">
          <IconTile tone="muted">
            <Icon name={KIND_ICON[row.consoleKind]} size="xs" />
          </IconTile>
          <Stack gap="tight" minWidth="none">
            {/* The badge wraps under a name that needs the width, rather than cutting it. */}
            <Stack direction="horizontal" gap="snug" align="center" wrap minWidth="none">
              <Text as="span" size="supporting" weight="emphasis" truncate title={row.name}>
                {row.name}
              </Text>
              {row.saysOrigin && <ManagedInGitBadge repository={row.repository} />}
            </Stack>
            <Text size="caption" color="subtle" truncate title={triggerSubtitle(row, sourceName)}>
              {triggerSubtitle(row, sourceName)}
            </Text>
          </Stack>
        </Stack>
      ),
    },
    {
      id: 'fires',
      header: 'Starts on',
      gridWidth: '8rem',
      minWidth: '6rem',
      cell: (row) => <StartsOn row={row} size="supporting" />,
    },
    {
      id: 'agent',
      header: 'Agent',
      gridWidth: '9rem',
      minWidth: '6.5rem',
      sortable: true,
      sortAccessor: targetLabel,
      cell: (row) => <Target row={row} size="supporting" />,
    },
    {
      id: 'state',
      header: 'State',
      gridWidth: '8rem',
      minWidth: '6.5rem',
      wrap: true,
      sortable: true,
      sortAccessor: (row) => row.state.label,
      cell: (row) => <StateLabel state={row.state} />,
    },
    {
      id: 'lastFired',
      header: 'Last fired',
      gridWidth: '6rem',
      minWidth: '5rem',
      sortable: true,
      sortAccessor: (row) => row.lastFiredAt ?? '',
      cell: (row) => (
        <Text size="supporting" color="muted" title={row.lastFiredAt ?? undefined}>
          <TimeAgo at={row.lastFiredAt} format={relativeTime} />
        </Text>
      ),
    },
    {
      id: 'activity',
      header: range,
      gridWidth: '6rem',
      minWidth: '4.5rem',
      cell: (row) =>
        row.hasActivity ? (
          <Stack gap="tight">
            <Sparkline
              values={row.activity}
              label={`${row.name}: runs started and failed over the last ${range}`}
            />
            {row.failures > 0 && (
              <Text size="micro" color="subtle">
                {row.failures} failed
              </Text>
            )}
          </Stack>
        ) : (
          <Text size="caption" color="subtle">
            —
          </Text>
        ),
    },
    {
      id: 'enabled',
      header: 'On',
      gridWidth: '4rem',
      minWidth: '3.5rem',
      align: 'right',
      locked: true,
      cell: (row) => <EnabledSwitch row={row} rules={rules} onToggle={onToggle} />,
    },
  ];
}

// ── Narrow row ────────────────────────────────────────────────────────────────

/**
 * One trigger on a narrow screen: the name alone with the switch at the right, then its state,
 * what it starts on and, unless the page is about it, the agent.
 */
function TriggerCard({
  row,
  onOpen,
  onToggle,
  rules,
  hideAgent,
}: {
  row: TriggerDisplayRow;
  onOpen: (t: TriggerRow) => void;
  onToggle: (t: TriggerRow) => void;
  rules: ToggleRules;
  hideAgent: boolean;
}) {
  return (
    <RecordCard
      title={row.name}
      trailing={<EnabledSwitch row={row} rules={rules} onToggle={onToggle} />}
      // The second line is the footer, so that it has the row's full width.
      footer={
        <Stack direction="horizontal" align="center" gap="cozy" wrap minWidth="none">
          <StateLabel state={row.state} />
          <StartsOn row={row} size="caption" />
          {!hideAgent && <Target row={row} size="caption" />}
          {row.saysOrigin && <ManagedInGitBadge repository={row.repository} />}
        </Stack>
      }
      onClick={() => onOpen(row)}
      label={`Open ${row.name}`}
    />
  );
}

// ── Search ────────────────────────────────────────────────────────────────────

function triggerMatchesSearch(row: TriggerDisplayRow, q: string): boolean {
  return (
    row.name.toLowerCase().includes(q) ||
    row.agentSlug.toLowerCase().includes(q) ||
    row.eventType.toLowerCase().includes(q) ||
    row.firesOnLabel.toLowerCase().includes(q)
  );
}

/** Used when the caller does not know source categories: every source reads as a webhook source. */
const noCategory = (): SourceCategory | undefined => undefined;

// ── Component ─────────────────────────────────────────────────────────────────

interface TriggerListProps {
  triggers: TriggerRow[];
  /** Resolves a webhook source id to its name for the row subtitle. */
  sourceName: (id: string) => string;
  /** Resolves a source id to its category, so a trigger on a chat source shows as a chat command. */
  sourceCategory?: (id: string) => SourceCategory | undefined;
  onOpen: (t: TriggerRow) => void;
  onToggle: (t: TriggerRow) => void;
  /** Whether the caller may run an agent; the on or off switch needs it. */
  canRunAgent: (agentTypeId: string) => boolean;
  /** Shown inside the frame when there are no rows. */
  emptyMessage: string;
  /** Segmented filter or similar, rendered in the toolbar's right slot. */
  quickFilters?: React.ReactNode;
  /** Action buttons (e.g. New trigger), rendered at the far right of the toolbar. */
  toolbarActions?: React.ReactNode;
  /**
   * Changes whenever the filters upstream change. A new value goes back to the first page,
   * keeping the search text and the focus.
   */
  resetKey?: string;
  /** Leaves out who each trigger starts, on a page that is about that one agent. */
  hideAgent?: boolean;
  /** Leaves out which triggers are managed in git, on a page where all of them come from one repository. */
  hideOrigin?: boolean;
  /** A filter the page holds is narrowing the rows. */
  filtered?: boolean;
  /** Clears the page's filters, offered as "Clear filters" when they leave no rows. */
  onClearFilters?: () => void;
  /** The window the activity column and failures cover. */
  window: TriggerStatsWindow;
}

export function TriggerList({
  triggers,
  sourceName,
  sourceCategory = noCategory,
  onOpen,
  onToggle,
  canRunAgent,
  emptyMessage,
  quickFilters,
  toolbarActions,
  resetKey = '',
  filtered = false,
  onClearFilters,
  hideAgent = false,
  hideOrigin = false,
  window: range,
}: TriggerListProps) {
  const isWide = useIsWide();
  // Pre-compute per-row derived values once. Multiple cells reference the same
  // values (failures, activity) — the view model ensures one computation, not
  // one per cell per render.
  const rows = useMemo<TriggerDisplayRow[]>(() => {
    const shown = triggers.map((t) => {
      const activity = firedPerBucket(t.stats);
      const failures = t.stats.failed;
      const consoleKind = consoleKindOf(t, sourceCategory);
      return {
        ...t,
        failures,
        activity,
        hasActivity: activity.some((v) => v > 0),
        lastFiredAt: t.stats.lastFiredAt,
        firesOnLabel: firesOn(t, consoleKind),
        consoleKind,
        state: triggerState(t),
        saysOrigin: t.declared && !hideOrigin,
      };
    });
    // The default order, which a column sort replaces: what needs attention, then by name.
    return shown.sort(
      (a, b) =>
        Number(needsAttention(b)) - Number(needsAttention(a)) || a.name.localeCompare(b.name),
    );
  }, [triggers, sourceCategory, hideOrigin]);

  const canWrite = useHasScope('triggers:write');
  const tenantLocked = useTenantLocked();
  const rules = useMemo<ToggleRules>(
    () => ({ canWrite, canRunAgent, tenantLocked }),
    [canWrite, canRunAgent, tenantLocked],
  );
  const columns = useMemo(
    () =>
      makeColumns(sourceName, onToggle, rules, range).filter(
        (column) => !hideAgent || column.id !== 'agent',
      ),
    [sourceName, onToggle, rules, range, hideAgent],
  );

  if (!isWide) {
    return (
      <RecordCardView
        resetKey={resetKey}
        items={rows}
        getKey={(row) => row.id}
        noun="triggers"
        searchFn={triggerMatchesSearch}
        searchPlaceholder="Search triggers…"
        emptyMessage={emptyMessage}
        emptyIcon="zap"
        filtered={filtered}
        filteredEmptyMessage="No triggers match"
        {...(onClearFilters !== undefined && { onClearFilters })}
        quickFilters={quickFilters}
        toolbarActions={toolbarActions}
        renderCard={(row) => (
          <TriggerCard
            row={row}
            onOpen={onOpen}
            onToggle={onToggle}
            rules={rules}
            hideAgent={hideAgent}
          />
        )}
      />
    );
  }

  return (
    <DataTable
      resetKey={resetKey}
      data={rows}
      columns={columns}
      getRowKey={(row) => row.id}
      noun="triggers"
      emptyMessage={emptyMessage}
      filtered={filtered}
      filteredEmptyMessage="No triggers match"
      {...(onClearFilters !== undefined && { onClearFilters })}
      onRowClick={onOpen}
      rowLabel={(row) => `Open ${row.name}`}
      searchFn={triggerMatchesSearch}
      searchPlaceholder="Search triggers…"
      quickFilters={quickFilters}
      toolbarActions={toolbarActions}
      pagination={{ pageSizeOptions: PAGE_SIZES, defaultPageSize: DEFAULT_PAGE_SIZE }}
    />
  );
}
