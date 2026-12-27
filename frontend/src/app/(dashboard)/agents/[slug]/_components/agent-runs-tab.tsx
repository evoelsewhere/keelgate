'use client';

/** @tier 3 — agents/[slug]-scoped. The agent detail page's Runs tab: a list of run rows. */

import { useMemo, useState } from 'react';
import { usePathname, useRouter } from 'next/navigation';
import {
  Button,
  DataTable,
  Icon,
  SegmentedControl,
  Skeleton,
  Stack,
  Text,
  ConfirmDialog,
  EmptyState,
} from '@keelgate/hades';

import { DelegatedRunNotice } from '../../_components/motif/delegated-run-notice';
import type { DataTableColumn } from '@keelgate/hades';
import { PermissionHint, RowActionIcon, useFitsTable, useIsWide } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { RunStateCounts } from '@keelgate/shared/api';
import { useAgentDetailContext } from '../_context/agent-detail-context';
import { RUN_FILTER_STATES } from '../_hooks/use-agent-detail';
import type { RunFilter } from '../_hooks/use-agent-detail';
import { runRowMatches } from '../../_types';
import type { RunRow } from '../../_types';
import { RunListRow } from '../../_components/run-row';
import { canStartRun } from '../../_components/agent-actions';
import { VERDICT_LABEL } from '../../_lib/grades';
import type { GradeFilter } from '../../_services/agents-api';

/** How many runs a filter matches, from the server's counts; undefined without them. */
function filterCount(counts: RunStateCounts | null, filter: RunFilter): number | undefined {
  if (!counts) return undefined;
  if (filter === 'all') return counts.total;
  return RUN_FILTER_STATES[filter].reduce((n, state) => n + (counts.by_state[state] ?? 0), 0);
}

/** The grade filter's stored fields: "Grader review-outcome, question read-callers, Fail". */
function gradeFilterText(f: GradeFilter): string {
  return [
    `Grader ${f.grader}`,
    f.question && `question ${f.question}`,
    f.verdict && VERDICT_LABEL[f.verdict],
  ]
    .filter(Boolean)
    .join(', ');
}

// ── Component ─────────────────────────────────────────────────────────────────

interface AgentRunsTabProps {
  onStartRun: () => void;
}

export function AgentRunsTab({ onStartRun }: AgentRunsTabProps) {
  const {
    agent,
    runs,
    stateCounts,
    runFilter,
    setRunFilter,
    gradeFilter,
    loadMoreRuns,
    status,
    error,
    refresh,
    deleteRun,
  } = useAgentDetailContext();
  const router = useRouter();
  const wide = useIsWide();
  const roomy = useFitsTable();
  const pathname = usePathname();
  // The page reads the grade filter from the URL, so clearing it rewrites the query.
  const clearGradeFilter = () => window.history.replaceState(null, '', `${pathname}?tab=runs`);

  const [deleteTarget, setDeleteTarget] = useState<RunRow | null>(null);
  const [isDeleting, setIsDeleting] = useState(false);
  const [deleteError, setDeleteError] = useState<string | null>(null);
  const handleDelete = async () => {
    if (!deleteTarget) return;
    setIsDeleting(true);
    setDeleteError(null);
    const result = await deleteRun(deleteTarget.id);
    setIsDeleting(false);
    if (result.error) {
      setDeleteError(result.error);
    } else {
      setDeleteTarget(null);
    }
  };

  const canRun = !!agent?.canRun;
  // The counts cover every run of the agent, not the runs a grade filter reads.
  const counts = gradeFilter ? null : stateCounts;
  const columns = useMemo<DataTableColumn<RunRow>[]>(
    () => [
      {
        id: 'started',
        header: 'Run',
        gridWidth: 'minmax(0, 1fr)',
        minWidth: wide ? '20rem' : '13rem',
        wrap: !wide,
        locked: true,
        sortAccessor: (row) => row.startedAt ?? row.createdAt,
        cell: (row) => (
          <RunListRow
            row={row}
            action={
              // A wide row keeps the button, off with its reason. A phone row has no room for a
              // control that can only refuse.
              (canRun || wide) && (
                // The button keeps its width; only the icon shows, on row hover or focus.
                <PermissionHint allowed={canRun} action="delete runs of this agent">
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    aria-label={`Delete run ${row.id.slice(0, 8)}`}
                    disabled={!canRun}
                    onClick={(e) => {
                      e.stopPropagation();
                      setDeleteError(null);
                      setDeleteTarget(row);
                    }}
                  >
                    <RowActionIcon name="trash" />
                  </Button>
                </PermissionHint>
              )
            }
          />
        ),
      },
    ],
    [canRun, wide],
  );

  // No runs, no filter and no error: the empty state stands in for the list.
  const hasList =
    status === 'error' ||
    status === 'loading' ||
    runFilter !== 'all' ||
    !!gradeFilter ||
    runs.rows.length > 0;
  const statusFilter = (
    <SegmentedControl
      aria-label="Filter runs by status"
      value={runFilter}
      onChange={(v) => setRunFilter(v as RunFilter)}
      options={[
        { value: 'all', label: 'All', count: filterCount(counts, 'all') },
        { value: 'active', label: 'Active', count: filterCount(counts, 'active') },
        { value: 'completed', label: 'Completed', count: filterCount(counts, 'completed') },
        { value: 'failed', label: 'Failed', count: filterCount(counts, 'failed') },
      ]}
    />
  );
  const gradeChip = gradeFilter && (
    <Stack direction="horizontal" align="center" gap="snug">
      <Text size="supporting" tabular>
        {gradeFilterText(gradeFilter)}
      </Text>
      <Button variant="ghost" size="sm" onClick={clearGradeFilter}>
        <Icon name="close" size="xs" />
        Clear filter
      </Button>
    </Stack>
  );
  const clearFilters = () => {
    if (runFilter !== 'all') setRunFilter('all');
    if (gradeFilter) clearGradeFilter();
  };
  const bodyState =
    status === 'loading' ? (
      // Stands in for the rows of the filter being read.
      <Stack gap="snug" padding="comfortable" role="status" aria-label="Loading runs">
        {Array.from({ length: 4 }, (_, i) => (
          <Skeleton key={i} shape="block" width="full" size="md" />
        ))}
      </Stack>
    ) : status === 'error' ? (
      <Stack role="alert">
        <EmptyState
          bare
          icon="triangle-alert"
          title="Runs did not load"
          description={error ?? 'Something went wrong.'}
          action={
            <Button variant="outline" size="sm" onClick={() => void refresh()}>
              Try again
            </Button>
          }
        />
      </Stack>
    ) : undefined;

  // No paddingTop on the root: Hades' TabsContent already provides the
  // uniform gap below the tab rail; adding more here doubled it on this tab.
  return (
    <Stack gap="snug">
      {/* Delegated agents run on behalf of their starter, so their runs are
          private — make that legible rather than leaving lists mysteriously short. */}
      {agent?.identityMode === 'delegated' && <DelegatedRunNotice />}
      {/* A narrow toolbar scrolls its filters sideways, which would cut the grade's name. */}
      {!roomy && gradeChip}
      {!hasList ? (
        <EmptyState
          icon="play-circle"
          title="No runs yet"
          description="Runs of this agent show here."
          {...(canRun && {
            action: (
              <Button
                variant="outline"
                onClick={onStartRun}
                disabled={!agent || !canStartRun(agent)}
                {...(agent?.state !== 'active' && { title: 'This agent is not ready' })}
              >
                Start run
              </Button>
            ),
          })}
        />
      ) : (
        <DataTable
          data={status === 'success' || status === 'idle' ? runs.rows : []}
          columns={columns}
          getRowKey={(row) => row.id}
          noun="runs"
          defaultSortId="started"
          defaultSortDir="desc"
          hideHeader
          columnToggle={false}
          searchFn={runRowMatches}
          // The search reads the rows that are loaded, which with more to load are not all.
          searchPlaceholder={runs.nextCursor ? 'Search loaded runs…' : 'Search runs…'}
          quickFilters={
            <>
              {statusFilter}
              {roomy && gradeChip}
            </>
          }
          filtered={runFilter !== 'all' || !!gradeFilter}
          onClearFilters={clearFilters}
          bodyState={bodyState}
          emptyMessage="No runs yet."
          filteredEmptyMessage={runs.nextCursor ? 'No loaded run matches.' : 'No runs match.'}
          rowLabel={(row) => `Open run ${row.id.slice(0, 8)}`}
          onRowClick={(row) => {
            if (agent) {
              router.push(APP_ROUTES.agents.run(agent.slug, row.id));
            }
          }}
        />
      )}

      {runs.nextCursor && status !== 'error' && (
        <Stack align="center" gap="tight" paddingBlock="tight">
          <Button
            variant="outline"
            size="sm"
            onClick={() => void loadMoreRuns()}
            disabled={runs.loadingMore}
          >
            {runs.loadingMore ? 'Loading…' : runs.loadMoreError ? 'Retry' : 'Load more runs'}
          </Button>
          {runs.loadMoreError && (
            <Text size="caption" color="status-error">
              {runs.loadMoreError}
            </Text>
          )}
        </Stack>
      )}

      <ConfirmDialog
        open={!!deleteTarget}
        title="Delete run"
        description={`Delete run ${deleteTarget?.id.slice(0, 8) ?? ''}? This will remove all events and messages and cannot be undone.`}
        confirmLabel="Delete"
        confirming={isDeleting}
        error={deleteError}
        onConfirm={() => void handleDelete()}
        onClose={() => {
          setDeleteTarget(null);
          setDeleteError(null);
        }}
      />
    </Stack>
  );
}
