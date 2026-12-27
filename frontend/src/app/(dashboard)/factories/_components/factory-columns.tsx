'use client';

/** @tier 3: factories-scoped. The columns of the factories table. */

import { Badge, Icon, IconTile, Skeleton, Stack, StatusDot, Text } from '@keelgate/hades';
import type { DataTableColumn } from '@keelgate/hades';
import { AgentAvatar, TimeAgo } from '@keelgate/components';
import { fmtUsd } from '@keelgate/utils';
import type { Factory, FactoryActivity } from '@keelgate/shared/api';
import { formatRelativeTime } from '../../agents/_types';
import { inWork, mayIn, orMore, waitsForReply, type StateWords } from '../_lib/factory-words';
import type { FactoryRow } from '../_lib/factory-rows';
import { FactoryRowActions } from './factory-row-actions';

/** What a factory does is a sentence, so it may take a second line. */
const TWO_LINES = {
  display: '-webkit-box',
  WebkitBoxOrient: 'vertical',
  WebkitLineClamp: 2,
  overflow: 'hidden',
} as const;

/** As many as the column has room for. */
const FACES = 4;

export function FactoryStateBadge({ text, tone }: StateWords) {
  return (
    <Badge variant="default" size="sm">
      <StatusDot status={tone} size="sm" aria-hidden />
      {text}
    </Badge>
  );
}

/** The team of the factory as faces, and how many more there are. */
export function FactoryTeam({ agents }: { agents: string[] }) {
  if (agents.length === 0)
    return (
      <Text size="supporting" color="subtle">
        none
      </Text>
    );
  return (
    <Stack
      direction="horizontal"
      align="center"
      gap="tight"
      role="img"
      aria-label={`${agents.length} ${agents.length === 1 ? 'agent' : 'agents'}: ${agents.join(', ')}`}
      title={agents.join(', ')}
    >
      {agents.slice(0, FACES).map((slug) => (
        <AgentAvatar key={slug} slug={slug} size={20} />
      ))}
      {agents.length > FACES && (
        <Text size="caption" color="muted" tabular>
          {`+${agents.length - FACES}`}
        </Text>
      )}
    </Stack>
  );
}

/** A figure once it is read: a dash for one that could not be. */
function Figure({
  row,
  children,
}: {
  row: FactoryRow;
  children: (a: FactoryActivity) => React.ReactNode;
}) {
  if (row.figures === undefined) return <Skeleton shape="line" width="half" size="sm" />;
  if (row.figures === null)
    return (
      <Text size="supporting" color="subtle">
        –
      </Text>
    );
  return <>{children(row.figures)}</>;
}

/** The factory's share of what all of them cost, as a thin bar under its amount. The amount says it in figures. */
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
          width: `${Math.min(share * 100, 100)}%`,
          borderRadius: 9999,
          background: 'var(--color-accent)',
        }}
      />
    </Stack>
  );
}

export interface FactoryColumnData {
  /** What all factories cost together. */
  total: number;
  /** The tenant takes its changes from its configuration repository. */
  locked: boolean;
  /** The factory that is being synced. */
  syncing: string | null;
  onSync: (factory: Factory) => void;
}

export function factoryColumns({
  total,
  locked,
  syncing,
  onSync,
}: FactoryColumnData): DataTableColumn<FactoryRow>[] {
  return [
    {
      id: 'name',
      header: 'Factory',
      gridWidth: 'minmax(0, 2fr)',
      minWidth: '15rem',
      locked: true,
      wrap: true,
      sortable: true,
      // General is what is left over, so it comes last.
      sortAccessor: ({ factory }) => (factory.general ? '\uffff' : factory.name),
      cell: ({ factory }) => {
        const says = factory.description || factory.import?.repository || '';
        return (
          <Stack direction="horizontal" align="center" gap="cozy" minWidth="none" title={says}>
            <IconTile>
              <Icon name="place-factories" size="sm" label="" />
            </IconTile>
            <Stack gap="none" minWidth="none">
              <Text size="supporting" weight="emphasis" truncate>
                {factory.name}
              </Text>
              <Text size="caption" color="muted" style={TWO_LINES}>
                {says}
              </Text>
            </Stack>
          </Stack>
        );
      },
    },
    {
      id: 'state',
      header: 'Status',
      gridWidth: '10.5rem',
      minWidth: '8rem',
      locked: true,
      wrap: true,
      cell: (row) => <FactoryStateBadge {...row.state} />,
    },
    {
      id: 'agents',
      header: 'Agents',
      gridWidth: '8.5rem',
      minWidth: '8rem',
      cell: (row) => <FactoryTeam agents={row.agents} />,
    },
    {
      id: 'work',
      header: 'In work',
      gridWidth: '5.5rem',
      minWidth: '5rem',
      align: 'right',
      sortable: true,
      sortAccessor: (row) => (row.figures ? inWork(row.figures) : -1),
      cell: (row) => (
        <Figure row={row}>
          {(a) => (
            <Stack gap="none" align="end">
              <Text size="supporting" tabular color={inWork(a) > 0 ? 'foreground' : 'subtle'}>
                {inWork(a)}
              </Text>
              {waitsForReply(a) > 0 && (
                <Text size="caption" tabular color="status-degraded">
                  {`${waitsForReply(a)} ${waitsForReply(a) === 1 ? 'waits' : 'wait'}`}
                </Text>
              )}
            </Stack>
          )}
        </Figure>
      ),
    },
    {
      id: 'runs',
      header: 'Runs, 7d',
      gridWidth: '5.5rem',
      minWidth: '5rem',
      align: 'right',
      sortable: true,
      sortAccessor: (row) => row.figures?.runs ?? -1,
      cell: (row) => (
        <Figure row={row}>
          {(a) => (
            <Text size="supporting" tabular color={a.runs > 0 ? 'foreground' : 'subtle'}>
              {orMore(a.runs, a.capped)}
            </Text>
          )}
        </Figure>
      ),
    },
    {
      id: 'spend',
      header: 'Spend, 7d',
      gridWidth: '7.5rem',
      minWidth: '6.5rem',
      align: 'right',
      sortable: true,
      sortAccessor: (row) => row.figures?.cost_usd ?? -1,
      cell: (row) => (
        <Figure row={row}>
          {(a) => (
            <Stack gap="tight">
              <Text size="supporting" tabular>
                {`${fmtUsd(a.cost_usd)}${a.capped ? '+' : ''}`}
              </Text>
              <ShareBar share={total > 0 ? a.cost_usd / total : 0} />
            </Stack>
          )}
        </Figure>
      ),
    },
    {
      id: 'repository',
      header: 'Repository',
      gridWidth: '13rem',
      minWidth: '10rem',
      defaultVisible: false,
      sortable: true,
      sortAccessor: (row) => row.factory.import?.repository ?? '',
      cell: ({ factory }) => (
        <Text mono size="caption" color="muted" truncate title={factory.import?.repository}>
          {factory.import?.repository ?? '–'}
        </Text>
      ),
    },
    {
      id: 'synced',
      header: 'Synced',
      gridWidth: '7rem',
      minWidth: '6rem',
      defaultVisible: false,
      sortable: true,
      sortAccessor: (row) => row.factory.import?.checked_at ?? '',
      cell: ({ factory }) => (
        <Text size="supporting" color="muted">
          {factory.import?.checked_at ? (
            <TimeAgo at={factory.import.checked_at} format={formatRelativeTime} />
          ) : (
            'not yet'
          )}
        </Text>
      ),
    },
    {
      id: 'actions',
      header: '',
      pinEnd: true,
      locked: true,
      gridWidth: '6rem',
      cell: ({ factory }) => (
        <FactoryRowActions
          factory={factory}
          canWrite={!locked && mayIn(factory, 'manage')}
          busy={syncing === factory.id}
          onSync={onSync}
        />
      ),
    },
  ];
}
