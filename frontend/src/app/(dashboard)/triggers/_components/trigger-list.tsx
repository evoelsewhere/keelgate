'use client';

/**
 * @tier 3 — triggers-owned, with two feature-area consumers: the Triggers page
 * and the agent detail page (`agents/[slug]/_components/agent-triggers-tab.tsx`).
 * Stays Tier 3 deliberately: every column renders the Triggers vocabulary
 * (kinds, trigger stats, admission state) that promotion would drag into
 * `src/components/`.
 *
 * The trigger list: one row per way work starts. A table from 768px up, stacked cards below.
 */

import { useMemo } from 'react';
import {
  Button,
  DataTable,
  Icon,
  IconTile,
  Sparkline,
  Stack,
  StatusDot,
  Text,
  Toggle,
  Badge,
} from '@keelgate/hades';
import type { DataTableColumn } from '@keelgate/hades';
import { consoleKindOf, KIND_ICON, relativeTime, runTargets, triggerToggleOpen } from '../_types';
import type { ConsoleKind, SourceCategory, TriggerRow } from '../_types';
import { chatEventLabel } from '../_lib/chat';
import { DEFAULT_PAGE_SIZE, PAGE_SIZES } from '@keelgate/lib/pagination';
import { firedPerBucket } from '../_types/stats';
import type { TriggerStatsWindow } from '@keelgate/shared/api';
import { useHasScope, useTenantLocked } from '../../_components/permissions-provider';
import { AgentAvatar, ManagedInGitBadge, PermissionHint, RecordCard } from '@keelgate/components';
import { RecordCardView } from './record-card-view';
import { useIsWide } from './use-is-wide';
import { StatusChip } from './status-chip';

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

/** Who the trigger starts: a routed set of agents, or one agent's slug. */
function targetLabel(row: TriggerRow): string {
  return row.routing !== null
    ? `Routed among ${row.routing.candidates.length} agents`
    : row.agentSlug;
}

/** The flags a trigger carries, most urgent first: failures, source gone, auto-paused, managed in git. */
function TriggerFlags({ row }: { row: TriggerDisplayRow }) {
  return (
    <>
      {row.failures > 0 && <StatusChip status="error">{row.failures} failed</StatusChip>}
      {row.sourceMissing && <StatusChip status="error">Source deleted</StatusChip>}
      {row.autoPausedAt !== null && <StatusChip status="degraded">Auto-paused</StatusChip>}
      {row.declared && <ManagedInGitBadge repository={row.repository} />}
    </>
  );
}

/** What switching a trigger on or off needs: write access, run authority, and an open switch. */
interface ToggleRules {
  canWrite: boolean;
  canRunAgent: (agentTypeId: string) => boolean;
  tenantLocked: boolean;
}

function toggleState(row: TriggerRow, rules: ToggleRules) {
  // Turning a trigger on or off also needs run authority on every agent it can start.
  const runs = runTargets(row).every(rules.canRunAgent);
  return {
    allowed: rules.canWrite && runs,
    disabled: !rules.canWrite || !runs || !triggerToggleOpen(row, rules.tenantLocked),
    action: rules.canWrite ? "run this trigger's agent" : 'turn triggers on or off',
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
      minWidth: '11rem',
      locked: true,
      cell: (row) => (
        <Stack direction="horizontal" gap="cozy" align="center" minWidth="none">
          <IconTile tone="muted">
            <Icon name={KIND_ICON[row.consoleKind]} size="xs" />
          </IconTile>
          <Stack gap="tight" minWidth="none">
            <Text mono size="supporting" weight="emphasis" truncate title={row.name}>
              {row.name}
            </Text>
            <Stack direction="horizontal" gap="snug" align="center" minWidth="none">
              <Text size="caption" color="subtle" truncate title={triggerSubtitle(row, sourceName)}>
                {triggerSubtitle(row, sourceName)}
              </Text>
              <TriggerFlags row={row} />
            </Stack>
          </Stack>
        </Stack>
      ),
    },
    {
      id: 'lastFired',
      header: 'Last fired',
      gridWidth: '118px',
      minWidth: '5.5rem',
      cell: (row) => (
        <Text size="supporting" color="muted" title={row.lastFiredAt ?? undefined}>
          {relativeTime(row.lastFiredAt)}
        </Text>
      ),
    },
    {
      id: 'activity',
      header: range,
      gridWidth: '96px',
      minWidth: '4.5rem',
      cell: (row) =>
        row.hasActivity ? (
          <Sparkline
            values={row.activity}
            tone={row.enabled ? 'accent' : 'muted'}
            label={`${row.name}: runs started and failed over the last ${range}`}
          />
        ) : (
          <Text size="caption" color="subtle">
            —
          </Text>
        ),
    },
    {
      id: 'fires',
      header: 'Fires',
      gridWidth: 'minmax(0, 168px)',
      minWidth: '7rem',
      cell: (row) => (
        <Stack direction="horizontal" minWidth="none">
          <Badge variant="elevated" size="sm" mono title={row.firesOnLabel}>
            {row.firesOnLabel}
          </Badge>
        </Stack>
      ),
    },
    {
      id: 'agent',
      header: 'Target agent',
      gridWidth: 'minmax(0, 148px)',
      minWidth: '7rem',
      cell: (row) =>
        row.routing !== null ? (
          <Stack direction="horizontal" gap="snug" align="center" minWidth="none">
            <IconTile size="sm">
              <Icon name="route" size="2xs" label="" />
            </IconTile>
            <Text size="supporting" color="muted" truncate title={targetLabel(row)}>
              {targetLabel(row)}
            </Text>
          </Stack>
        ) : (
          <Stack direction="horizontal" gap="snug" align="center" minWidth="none">
            <AgentAvatar slug={row.agentSlug} size={24} />
            <Text size="supporting" color="muted" truncate title={row.agentSlug}>
              {row.agentSlug}
            </Text>
          </Stack>
        ),
    },
    {
      id: 'enabled',
      header: 'Enabled',
      gridWidth: '74px',
      minWidth: '4.5rem',
      align: 'right',
      locked: true,
      cell: (row) => {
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
      },
    },
  ];
}

// ── Card ──────────────────────────────────────────────────────────────────────

/**
 * One trigger on a narrow screen. The header leads with the figure that decides whether to open
 * it (failures, else when it last fired); the on or off switch is a full-height button in the
 * footer, so it is a real touch target rather than a 20px track.
 */
function TriggerCard({
  row,
  sourceName,
  onOpen,
  onToggle,
  rules,
}: {
  row: TriggerDisplayRow;
  sourceName: (id: string) => string;
  onOpen: (t: TriggerRow) => void;
  onToggle: (t: TriggerRow) => void;
  rules: ToggleRules;
}) {
  const state = toggleState(row, rules);
  return (
    <RecordCard
      title={row.name}
      mono
      subtitle={triggerSubtitle(row, sourceName)}
      trailing={
        row.failures > 0 ? (
          <StatusChip status="error">{row.failures} failed</StatusChip>
        ) : (
          <Text size="caption" color="muted">
            {relativeTime(row.lastFiredAt)}
          </Text>
        )
      }
      fields={[
        ...(row.failures > 0
          ? [{ label: 'Last fired', value: relativeTime(row.lastFiredAt) }]
          : []),
        { label: 'Fires', value: row.firesOnLabel },
        {
          label: 'Target',
          value:
            row.routing !== null ? (
              targetLabel(row)
            ) : (
              <Stack direction="horizontal" align="center" gap="tight" minWidth="none">
                <AgentAvatar slug={row.agentSlug} size={20} />
                <Text size="caption" truncate title={row.agentSlug}>
                  {row.agentSlug}
                </Text>
              </Stack>
            ),
        },
      ]}
      footer={
        <Stack
          direction="horizontal"
          wrap
          align="center"
          justify="between"
          gap="snug"
          onClick={(e) => e.stopPropagation()}
          onKeyDown={(e) => e.stopPropagation()}
        >
          <Stack direction="horizontal" wrap align="center" gap="snug" minWidth="none">
            <StatusDot status={row.enabled ? 'healthy' : 'idle'} size="sm" />
            <Text size="caption" color="muted">
              {row.enabled ? 'Enabled' : 'Disabled'}
            </Text>
            {row.autoPausedAt !== null && <StatusChip status="degraded">Auto-paused</StatusChip>}
            {row.sourceMissing && <StatusChip status="error">Source deleted</StatusChip>}
            {row.declared && <ManagedInGitBadge repository={row.repository} />}
          </Stack>
          <PermissionHint allowed={state.allowed} action={state.action}>
            <Button
              variant="outline"
              size="lg"
              disabled={state.disabled}
              onClick={() => onToggle(row)}
              aria-label={`${row.enabled ? 'Disable' : 'Enable'} ${row.name}`}
            >
              {row.enabled ? 'Disable' : 'Enable'}
            </Button>
          </PermissionHint>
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
   * Changes whenever the filters upstream change. A new value remounts the
   * DataTable, resetting all internal state including the current page.
   */
  resetKey?: string;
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
  window: range,
}: TriggerListProps) {
  const isWide = useIsWide();
  // Pre-compute per-row derived values once. Multiple cells reference the same
  // values (failures, activity) — the view model ensures one computation, not
  // one per cell per render.
  const rows = useMemo<TriggerDisplayRow[]>(
    () =>
      triggers.map((t) => {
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
        };
      }),
    [triggers, sourceCategory],
  );

  const canWrite = useHasScope('triggers:write');
  const tenantLocked = useTenantLocked();
  const rules = useMemo<ToggleRules>(
    () => ({ canWrite, canRunAgent, tenantLocked }),
    [canWrite, canRunAgent, tenantLocked],
  );
  const columns = useMemo(
    () => makeColumns(sourceName, onToggle, rules, range),
    [sourceName, onToggle, rules, range],
  );

  if (!isWide) {
    return (
      <RecordCardView
        key={resetKey}
        items={rows}
        getKey={(row) => row.id}
        noun="triggers"
        searchFn={triggerMatchesSearch}
        searchPlaceholder="Search triggers…"
        emptyMessage={emptyMessage}
        emptyIcon="zap"
        quickFilters={quickFilters}
        toolbarActions={toolbarActions}
        renderCard={(row) => (
          <TriggerCard
            row={row}
            sourceName={sourceName}
            onOpen={onOpen}
            onToggle={onToggle}
            rules={rules}
          />
        )}
      />
    );
  }

  return (
    <DataTable
      key={resetKey}
      data={rows}
      columns={columns}
      getRowKey={(row) => row.id}
      noun="triggers"
      emptyMessage={emptyMessage}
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
