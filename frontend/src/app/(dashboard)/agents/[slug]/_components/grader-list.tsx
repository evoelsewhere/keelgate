'use client';

/**
 * @tier 3 · agents/[slug]-scoped. The Grades tab's list: each Grader's pass rate over its last
 * `WINDOW` graded runs against its `minPassRate`, in the API's order, failing first.
 */

import { useState } from 'react';
import {
  Button,
  DataTable,
  EmptyState,
  Heading,
  Icon,
  SegmentedControl,
  Stack,
  Text,
  type DataTableColumn,
} from '@keelgate/hades';
import { useIsWide } from '@keelgate/components';
import { DEFAULT_PAGE_SIZE, PAGE_SIZES } from '@keelgate/lib/pagination';
import type { GraderStatus, GraderSummary } from '@keelgate/shared/api';
import { GRADER_STATUS_LABEL, WINDOW, graderName, passRate } from '../../_lib/grades';

/** "52% passed, needs 90%"; the minimum only when the Grader sets one. */
function RateText({ g }: { g: GraderSummary }) {
  const rate = passRate(g.passed, g.graded);
  if (rate === null) return null;
  return (
    // Status colour stays on the icon beside the name (DESIGN.md).
    <Text size="supporting" tabular>
      {rate}% passed
      {g.min_pass_rate !== null && (
        <Text as="span" size="supporting" color="subtle">
          , needs {g.min_pass_rate}%
        </Text>
      )}
    </Text>
  );
}

const STATUS_ICON = {
  failing: { name: 'circle-x', color: 'status-error' },
  passing: { name: 'circle-check', color: 'status-healthy' },
  no_minimum: { name: 'minus', color: 'subtle' },
  not_enough_runs: { name: 'clock', color: 'subtle' },
} as const satisfies Record<GraderStatus, { name: string; color: string }>;

type Filter = 'all' | 'failing' | 'passing' | 'no_minimum';

const FILTER_LABEL: Record<Filter, string> = {
  all: 'All',
  failing: 'Failing',
  passing: 'Passing',
  no_minimum: 'No minimum',
};

const matches = (g: GraderSummary, q: string) =>
  g.name.toLowerCase().includes(q) || g.description.toLowerCase().includes(q);

const COLUMNS: DataTableColumn<GraderSummary>[] = [
  {
    id: 'grader',
    header: 'Grader',
    gridWidth: 'minmax(0, 1fr)',
    cell: (g) => {
      const icon = STATUS_ICON[g.status];
      return (
        <Stack direction="horizontal" align="start" gap="snug" minWidth="none">
          <Icon
            name={icon.name}
            size="sm"
            color={icon.color}
            label={GRADER_STATUS_LABEL[g.status]}
          />
          <Stack gap="tight" minWidth="none">
            <Text
              size="supporting"
              weight={g.status === 'failing' ? 'emphasis' : 'regular'}
              truncate
            >
              {graderName(g)}
            </Text>
            <Text size="caption" color="subtle" mono>
              {g.name}
            </Text>
          </Stack>
        </Stack>
      );
    },
  },
  {
    id: 'rate',
    header: 'Passed',
    gridWidth: '11rem',
    align: 'right',
    cell: (g) =>
      g.status === 'not_enough_runs' ? (
        <Text size="supporting" color="subtle" tabular>
          {GRADER_STATUS_LABEL.not_enough_runs}
        </Text>
      ) : (
        <RateText g={g} />
      ),
  },
  {
    id: 'runs',
    header: 'Runs',
    gridWidth: '7rem',
    align: 'right',
    cell: (g) => (
      <Text size="supporting" color="muted" tabular>
        {g.graded}
        {g.too_large > 0 && `, ${g.too_large} too large`}
      </Text>
    ),
  },
];

/** On a phone the three columns are one: the Grader's name on two lines, then its rate and runs. */
const STACKED_COLUMNS: DataTableColumn<GraderSummary>[] = [
  {
    id: 'grader',
    header: 'Grader',
    gridWidth: 'minmax(0, 1fr)',
    wrap: true,
    cell: (g) => {
      const icon = STATUS_ICON[g.status];
      return (
        <Stack direction="horizontal" align="start" gap="snug" minWidth="none">
          <Icon
            name={icon.name}
            size="sm"
            color={icon.color}
            label={GRADER_STATUS_LABEL[g.status]}
          />
          <Stack gap="tight" minWidth="none" grow>
            <Text size="supporting" weight={g.status === 'failing' ? 'emphasis' : 'regular'}>
              {graderName(g)}
            </Text>
            <Text size="caption" color="subtle" mono truncate title={g.name}>
              {g.name}
            </Text>
            <Stack direction="horizontal" align="baseline" justify="between" gap="snug" wrap>
              {g.status === 'not_enough_runs' ? (
                <Text size="supporting" color="subtle">
                  {GRADER_STATUS_LABEL.not_enough_runs}
                </Text>
              ) : (
                <RateText g={g} />
              )}
              <Text size="caption" color="muted" tabular>
                {g.graded} graded
                {g.too_large > 0 && `, ${g.too_large} too large`}
              </Text>
            </Stack>
          </Stack>
        </Stack>
      );
    },
  },
];

/** The agent's Graders in the API's order, failing first. */
export function GradersList({
  graders,
  onOpen,
  onNew,
}: {
  graders: GraderSummary[];
  onOpen: (name: string) => void;
  /** Absent when the caller may not change the agent's Graders. */
  onNew?: () => void;
}) {
  const [filter, setFilter] = useState<Filter>('all');
  const wide = useIsWide();
  const newButton = onNew && (
    <Button variant="outline" size="sm" onClick={onNew}>
      <Icon name="plus" size="xs" />
      New Grader
    </Button>
  );
  if (!graders.length)
    return (
      <EmptyState
        icon="file-check"
        title="No graders"
        description="A Grader asks a model fixed questions about each run of this agent."
        action={newButton}
      />
    );

  const count = (f: Filter) =>
    f === 'all' ? graders.length : graders.filter((g) => g.status === f).length;
  const rows = filter === 'all' ? graders : graders.filter((g) => g.status === filter);

  const failing = count('failing');
  return (
    <Stack gap="cozy" minWidth="none">
      <Stack direction="horizontal" align="start" justify="between" gap="snug" wrap>
        <Stack gap="tight">
          <Heading variant="label" asChild>
            <Stack role="heading" aria-level={2}>
              {failing} of {graders.length} graders failing
            </Stack>
          </Heading>
          <Text size="supporting" color="muted" tabular>
            Last {WINDOW} graded runs of each
          </Text>
        </Stack>
        {newButton}
      </Stack>
      <DataTable
        // A new filter starts again from page one, and keeps the search and the focus.
        resetKey={filter}
        data={rows}
        columns={wide ? COLUMNS : STACKED_COLUMNS}
        hideHeader={!wide}
        getRowKey={(g) => g.name}
        columnToggle={false}
        noun="graders"
        onRowClick={(g) => onOpen(g.name)}
        rowLabel={(g) => `Open ${graderName(g)}`}
        searchFn={matches}
        searchPlaceholder="Search graders…"
        emptyMessage="No graders match this filter."
        filtered={filter !== 'all'}
        onClearFilters={() => setFilter('all')}
        quickFilters={
          <SegmentedControl
            aria-label="Grader status"
            value={filter}
            onChange={(v) => setFilter(v as Filter)}
            options={(Object.keys(FILTER_LABEL) as Filter[]).map((f) => ({
              value: f,
              label: FILTER_LABEL[f],
              count: count(f),
            }))}
          />
        }
        pagination={{ pageSizeOptions: PAGE_SIZES, defaultPageSize: DEFAULT_PAGE_SIZE }}
      />
    </Stack>
  );
}
