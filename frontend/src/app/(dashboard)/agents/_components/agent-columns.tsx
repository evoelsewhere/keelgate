'use client';

/** @tier 3 — agents-scoped. The columns of the agents table. */

import { Badge, Stack, Text } from '@keelgate/hades';
import type { DataTableColumn } from '@keelgate/hades';
import { AgentAvatar, StatusBadge, TimeAgo, Branded } from '@keelgate/components';
import { fmtUsd } from '@keelgate/utils';
import { AGENT_STATE_LABEL, AGENT_STATE_STATUS, formatRelativeTime } from '../_types';
import type { AgentListRow } from '../_types';
import type { Period } from '../_lib/spend';
import { AgentRowActions, canMove } from './agent-actions';
import { OriginBadge } from '../../factories/_components/factory-badge';
import type { FactoryRef } from '../../factories/_hooks/use-factories';

/** What the table knows about the agents beside the agents themselves. */
export interface AgentColumnData {
  period: Period;
  /** Runs live now by agent id, or null when the counts could not be read. */
  live: Record<string, number> | null;
  /** Spend in the period by agent slug, or null when it could not be read. */
  spend: { byAgent: Record<string, number>; total: number } | null;
  /** The factories the agents came from, by the agent's id. Without it the rows do not say where an agent comes from. */
  factoryOf?: ReadonlyMap<string, FactoryRef> | undefined;
  onRun: (agent: AgentListRow) => void;
  onMove?: ((agent: AgentListRow) => void) | undefined;
}

/** The agent's share of all spend, as a thin bar under its amount. The amount says it in figures. */
function ShareBar({ share }: { share: number }) {
  return (
    <Stack
      aria-hidden
      gap="none"
      style={{ height: 3, borderRadius: 9999, background: 'var(--color-border-subtle)' }}
    >
      <Stack
        gap="none"
        style={{
          height: 3,
          width: `${Math.min(share, 100)}%`,
          borderRadius: 9999,
          background: 'var(--color-accent)',
        }}
      />
    </Stack>
  );
}

export function agentColumns({
  period,
  live,
  spend,
  factoryOf,
  onRun,
  onMove,
}: AgentColumnData): DataTableColumn<AgentListRow>[] {
  const costOf = (row: AgentListRow) => spend?.byAgent[row.slug] ?? 0;
  return [
    {
      id: 'name',
      header: 'Agent',
      gridWidth: 'minmax(0, 2fr)',
      minWidth: '13.5rem',
      locked: true,
      sortable: true,
      sortAccessor: (row) => row.name,
      cell: (row) => (
        <Stack
          direction="horizontal"
          align="center"
          gap="cozy"
          minWidth="none"
          {...(row.description && { title: row.description })}
        >
          <AgentAvatar slug={row.slug} size={32} />
          <Stack gap="none" minWidth="none">
            <Text size="supporting" weight="emphasis" truncate>
              {row.name}
            </Text>
            <Text mono size="caption" color="muted" truncate>
              {row.slug}
            </Text>
          </Stack>
        </Stack>
      ),
    },
    {
      id: 'state',
      header: 'Status',
      gridWidth: '9rem',
      minWidth: '8rem',
      locked: true,
      wrap: true,
      cell: (row) => (
        <Stack align="start" gap="tight">
          <StatusBadge
            status={AGENT_STATE_STATUS[row.state] ?? 'unknown'}
            label={AGENT_STATE_LABEL[row.state]}
          />
          {row.identityMode === 'delegated' && (
            <Badge variant="default" size="sm">
              Delegated
            </Badge>
          )}
          {/* The column is too narrow for a repository, so the tooltip names it. */}
          {factoryOf && (row.declared || factoryOf.has(row.id)) && (
            <Stack
              maxWidth="full"
              {...(row.repository && { title: `Managed by ${row.repository}` })}
            >
              <OriginBadge factory={factoryOf.get(row.id)} />
            </Stack>
          )}
        </Stack>
      ),
    },
    {
      id: 'runtime',
      header: 'Runtime',
      gridWidth: '8rem',
      minWidth: '6rem',
      locked: true,
      cell: (row) => (
        <Branded name={row.frameworkKey}>
          <Text size="supporting">{row.framework}</Text>
        </Branded>
      ),
    },
    {
      id: 'running',
      header: 'Running',
      gridWidth: '5.5rem',
      minWidth: '4.5rem',
      align: 'right',
      locked: true,
      cell: (row) => {
        const count = live ? (live[row.id] ?? 0) : null;
        return (
          <Text size="supporting" tabular color={count ? 'foreground' : 'subtle'}>
            {count ?? '–'}
          </Text>
        );
      },
    },
    {
      id: 'spend',
      header: `Spend, ${period}`,
      gridWidth: '10rem',
      minWidth: '7rem',
      align: 'right',
      locked: true,
      sortable: true,
      sortAccessor: costOf,
      cell: (row) => (
        <Stack gap="tight">
          <Text size="supporting" tabular>
            {spend ? fmtUsd(costOf(row)) : '–'}
          </Text>
          {spend && <ShareBar share={spend.total > 0 ? (costOf(row) / spend.total) * 100 : 0} />}
        </Stack>
      ),
    },
    {
      id: 'created',
      header: 'Created',
      gridWidth: '7rem',
      minWidth: '6rem',
      defaultVisible: false,
      sortable: true,
      sortAccessor: (row) => row.createdAt,
      cell: (row) => (
        <Text size="supporting" color="muted">
          <TimeAgo at={row.createdAt} format={formatRelativeTime} />
        </Text>
      ),
    },
    {
      id: 'actions',
      header: '',
      pinEnd: true,
      locked: true,
      gridWidth: '6rem',
      cell: (row) => (
        <AgentRowActions agent={row} onRun={onRun} {...(canMove(row) && { onMove })} />
      ),
    },
  ];
}
