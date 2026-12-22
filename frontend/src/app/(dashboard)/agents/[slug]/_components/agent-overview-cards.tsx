'use client';

/**
 * @tier 3 · agents/[slug]-scoped. The Overview tab's cards: the newest runs, what the agent may
 * access, how long its runs take, and the rest about it.
 */

import { useMemo } from 'react';
import { useRouter } from 'next/navigation';
import {
  Button,
  Card,
  CardContent,
  CardHeader,
  DataTable,
  EmptyState,
  FactList,
  Icon,
  SectionLabel,
  Stack,
  Text,
} from '@keelgate/hades';
import type { DataTableColumn, Fact } from '@keelgate/hades';
import { useIsWide } from '@keelgate/components';
import { fmtDate } from '@keelgate/utils';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { AgentRunStats } from '@keelgate/shared/api';
import { useAgentDetailContext } from '../_context/agent-detail-context';
import type { AgentTypeRow, RunRow } from '../../_types';
import { canStartRun } from '../../_components/agent-actions';
import { RunListRow } from '../../_components/run-row';
import { groupScopes } from '../../_lib/access';
import { DurationHistogram } from './duration-histogram';

const RECENT_RUNS = 5;

interface RecentRunsCardProps {
  /** Switches the page to the Runs tab. */
  onViewAll: () => void;
  onStartRun: () => void;
}

/** The five newest runs as Runs tab rows, without headers or row controls. */
export function RecentRunsCard({ onViewAll, onStartRun }: RecentRunsCardProps) {
  const { agent, recentRuns } = useAgentDetailContext();
  const router = useRouter();
  const wide = useIsWide();

  const rows = useMemo(
    () =>
      [...recentRuns]
        .sort((a, b) => (b.startedAt ?? b.createdAt).localeCompare(a.startedAt ?? a.createdAt))
        .slice(0, RECENT_RUNS),
    [recentRuns],
  );

  const columns = useMemo<DataTableColumn<RunRow>[]>(
    () => [
      {
        id: 'run',
        header: 'Run',
        gridWidth: 'minmax(0, 1fr)',
        minWidth: wide ? '16rem' : '13rem',
        // On a phone the title takes a second line.
        wrap: !wide,
        locked: true,
        // The card is narrower than the Runs tab, so one delivery chip shows before "+N".
        cell: (row) => <RunListRow row={row} maxChips={1} />,
      },
    ],
    [wide],
  );

  return (
    <DataTable
      data={rows}
      columns={columns}
      getRowKey={(row) => row.id}
      noun="runs"
      hideHeader
      columnToggle={false}
      toolbarTitle={
        <Text size="supporting" weight="emphasis">
          Recent runs
        </Text>
      }
      toolbarActions={
        <Button variant="ghost" size="sm" onClick={onViewAll}>
          View all runs
          <Icon name="chevron-right" size="2xs" />
        </Button>
      }
      {...(rows.length === 0 && {
        bodyState: (
          <EmptyState
            bare
            icon="play-circle"
            title="No runs yet"
            description="Runs of this agent show here."
            {...(agent?.canRun && {
              action: (
                <Button
                  variant="outline"
                  size="sm"
                  disabled={!canStartRun(agent)}
                  onClick={onStartRun}
                >
                  Start run
                </Button>
              ),
            })}
          />
        ),
      })}
      onRowClick={(row) => {
        if (agent) router.push(APP_ROUTES.agents.run(agent.slug, row.id));
      }}
      rowLabel={(row) => `Open run ${row.id.slice(0, 8)}`}
    />
  );
}

/**
 * A scope on one chip that wraps after a ":" or a "." where it is wider than the card. Each part is
 * a box of its own, so copying the text gives the scope without added characters.
 */
function ScopeTag({ scope }: { scope: string }) {
  const parts = scope.split(/(?<=[:.])/);
  return (
    <Stack
      direction="horizontal"
      wrap
      gap="none"
      maxWidth="full"
      title={scope}
      style={{
        borderRadius: 'var(--radius-sm)',
        boxShadow: 'inset 0 0 0 1px var(--color-border-subtle)',
        background: 'var(--color-surface-elevated)',
        padding: '1px 6px',
      }}
    >
      {parts.map((part, i) => (
        <Text
          key={i}
          as="span"
          mono
          size="caption"
          style={{ display: 'inline-block', overflowWrap: 'anywhere' }}
        >
          {part}
        </Text>
      ))}
    </Stack>
  );
}

/** What the agent may access, by what it opens; `onAdd` is given to a person who may change it. */
export function AccessCard({ agent, onAdd }: { agent: AgentTypeRow; onAdd?: () => void }) {
  const groups = groupScopes(agent.grantScopes);
  return (
    <Card column>
      <CardHeader compact title="Access" divider />
      <CardContent padded>
        {groups.length > 0 ? (
          <Stack gap="cozy">
            {groups.map((group) => (
              <Stack key={group.label} gap="tight">
                <SectionLabel>{group.label}</SectionLabel>
                <Stack direction="horizontal" align="start" gap="tight" wrap>
                  {group.scopes.map((scope) => (
                    <ScopeTag key={scope} scope={scope} />
                  ))}
                </Stack>
              </Stack>
            ))}
          </Stack>
        ) : (
          <Stack gap="snug" align="start">
            <Text size="supporting" color="muted">
              This agent has no access yet
            </Text>
            {onAdd && (
              <Button variant="outline" size="sm" onClick={onAdd}>
                Add access
              </Button>
            )}
          </Stack>
        )}
      </CardContent>
    </Card>
  );
}

export function DurationCard({
  durations,
  finished,
}: {
  durations: AgentRunStats['durations'];
  finished: number;
}) {
  return (
    <Card column>
      <CardHeader compact title="Run duration" divider />
      <CardContent padded>
        <DurationHistogram durations={durations} finished={finished} />
      </CardContent>
    </Card>
  );
}

/** What the header does not already say about the agent. */
export function AboutCard({ agent }: { agent: AgentTypeRow }) {
  const facts: Fact[] = [
    { label: 'Created', value: fmtDate(agent.createdAt) },
    { label: 'Last updated', value: fmtDate(agent.updatedAt) },
    { label: 'Max concurrent runs', value: agent.maxConcurrentRuns },
    ...(agent.declared && agent.repository
      ? [{ label: 'Repository', value: agent.repository, mono: true }]
      : []),
  ];
  return (
    <Card column>
      <CardHeader compact title="About" divider />
      <CardContent padded>
        <FactList facts={facts} />
      </CardContent>
    </Card>
  );
}
