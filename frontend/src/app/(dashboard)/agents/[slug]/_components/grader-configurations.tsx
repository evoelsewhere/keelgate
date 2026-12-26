'use client';

/**
 * @tier 3 · agents/[slug]-scoped. A Grader's pass rate for each of the agent's latest
 * configurations, on the Grader page. A rate over few runs says so.
 */

import { DataTable, Stack, Text, type DataTableColumn } from '@keelgate/hades';
import { useIsWide, useNow } from '@keelgate/components';
import type { GraderConfiguration } from '@keelgate/shared/api';
import { formatRelativeTime, shortRelativeTime } from '../../_types';

/** "75%", and ", few runs" while the count is small. */
function Rate({ c }: { c: GraderConfiguration }) {
  return (
    <Text size="supporting" tabular>
      {Math.round(c.rate * 100)}%
      {!c.enough_runs && (
        <Text as="span" size="supporting" color="subtle">
          , few runs
        </Text>
      )}
    </Text>
  );
}

function Digest({ c }: { c: GraderConfiguration }) {
  return (
    <Text size="supporting" mono title={c.digest}>
      {c.digest.slice(0, 7)}
    </Text>
  );
}

function Passed({ c }: { c: GraderConfiguration }) {
  return (
    <Text size="supporting" tabular>
      {c.passed} of {c.graded}
    </Text>
  );
}

function Ago({ at, now }: { at: string; now: number }) {
  return (
    <Text size="supporting" color="subtle" tabular title={formatRelativeTime(at, now)}>
      {shortRelativeTime(at, now)}
    </Text>
  );
}

export function GraderConfigurations({ rows }: { rows: GraderConfiguration[] }) {
  const wide = useIsWide();
  const now = useNow();
  if (!rows.length) return null;
  // A phone has no room for the columns, so a configuration's facts stack in one cell.
  const columns: DataTableColumn<GraderConfiguration>[] = wide
    ? [
        {
          id: 'digest',
          header: 'Configuration',
          gridWidth: 'minmax(0, 1fr)',
          cell: (c) => <Digest c={c} />,
        },
        {
          id: 'first',
          header: 'First run',
          gridWidth: '6rem',
          cell: (c) => <Ago at={c.first_run_at} now={now} />,
        },
        {
          id: 'last',
          header: 'Last run',
          gridWidth: '6rem',
          cell: (c) => <Ago at={c.last_run_at} now={now} />,
        },
        {
          id: 'passed',
          header: 'Passed',
          gridWidth: '7rem',
          align: 'right',
          cell: (c) => <Passed c={c} />,
        },
        {
          id: 'rate',
          header: 'Pass rate',
          gridWidth: '9rem',
          align: 'right',
          cell: (c) => <Rate c={c} />,
        },
      ]
    : [
        {
          id: 'configuration',
          header: 'Configuration',
          gridWidth: 'minmax(0, 1fr)',
          wrap: true,
          cell: (c) => (
            <Stack gap="tight" minWidth="none">
              <Stack direction="horizontal" align="center" justify="between" gap="snug">
                <Digest c={c} />
                <Rate c={c} />
              </Stack>
              <Text size="caption" color="subtle" tabular>
                {c.passed} of {c.graded} passed, first run {shortRelativeTime(c.first_run_at, now)},
                last run {shortRelativeTime(c.last_run_at, now)}
              </Text>
            </Stack>
          ),
        },
      ];
  return (
    <Stack gap="snug">
      <DataTable
        data={rows}
        columns={columns}
        getRowKey={(c) => c.digest}
        hideHeader={!wide}
        columnToggle={false}
        noun="configurations"
        toolbarTitle={
          <Text size="supporting" weight="emphasis">
            Pass rate by configuration
          </Text>
        }
      />
      <Text size="caption" color="muted">
        This is not a controlled comparison. Each configuration did the work that came in while it
        was in use, and that work differed.
      </Text>
    </Stack>
  );
}
