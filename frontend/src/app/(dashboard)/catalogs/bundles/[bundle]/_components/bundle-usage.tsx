'use client';

/** @tier 3 — skills/bundles/[bundle]-scoped. Bundle metrics and expandable run history. */
import { useState, useRef } from 'react';
import { Bar, BarChart, CartesianGrid, Tooltip, XAxis, YAxis } from 'recharts';
import {
  Button,
  Card,
  CardContent,
  CardHeader,
  ChartContainer,
  ChartTooltipContent,
  DataTable,
  EmptyState,
  Icon,
  MetricStrip,
  Progress,
  SegmentedControl,
  Stack,
  Text,
  type DataTableColumn,
} from '@keelgate/hades';
import { fmtNum as fmt } from '@keelgate/utils';
import { formatRate, usageRate } from '../../../_components/usage-format';
import { RecordCard, RecordCardList, useFitsTable } from '@keelgate/components';
import type { Period } from '../../../../agents/_lib/spend';
import { BundleUsageSkeleton } from './bundle-usage-skeleton';
import { RunHistory } from './run-history';
import {
  initialHistory,
  previewRows,
  type HistoryQuery,
  type RunFilters,
  type UsageWindow,
  type UsageLoader,
  type RunHref,
} from '../../../_types/usage';
import { useUsage } from '../../../_components/use-usage';
import { UsageSection } from '../../../_components/usage-section';
import { bucketDay, UsageFailed, UsagePeriod } from '../../../_components/usage-controls';

const config = {
  used: { label: 'Used', color: 'var(--color-accent)' },
  // A light neutral: the runs without use must not outshout the rest.
  other: { label: 'No use recorded', color: 'var(--color-border-subtle)' },
};

function Summary({
  data,
  period,
  inspect,
}: {
  data: UsageWindow;
  period: Period;
  inspect: (outcome: string) => void;
}) {
  const { total, buckets } = data;
  const hourly = period === '24h';
  const points = buckets.map((b) => ({
    ...b,
    other: b.attached - b.used,
    label: hourly ? new Date(b.at).toISOString().slice(11, 16) : bucketDay(b.at),
  }));
  const several = total.used - data.single;
  return (
    <Stack gap="comfortable">
      <MetricStrip
        aria-label="Bundle usage figures"
        metrics={[
          {
            id: 'rate',
            label: 'Usage rate',
            value: formatRate(total.used, total.attached),
            hint: `${fmt(total.used)} of ${fmt(total.attached)} runs used a skill`,
          },
          { id: 'attached', label: 'Runs with bundle', value: fmt(total.attached) },
          {
            id: 'calls',
            label: 'Skill calls',
            value: fmt(total.calls),
            hint: `${fmt(data.repeats)} runs repeat a skill`,
          },
          // A press lists these runs in the history below.
          {
            id: 'one',
            label: 'Runs with one call',
            value: fmt(data.single),
            onSelect: () => inspect('One call'),
          },
          {
            id: 'several',
            label: 'Runs with several calls',
            value: fmt(several),
            onSelect: () => inspect('Several calls'),
          },
        ]}
      />
      <Card column>
        <CardHeader
          compact
          divider
          title="Runs with bundle attached"
          action={
            <Text size="caption" color="muted">
              {hourly ? 'Hourly, UTC' : 'Daily, UTC'}
            </Text>
          }
        />
        <CardContent padded compact grow>
          <Stack gap="snug">
            <ChartContainer config={config} height={128}>
              <BarChart
                data={points}
                margin={{ left: 0, right: 4, top: 5, bottom: 0 }}
                barCategoryGap="18%"
              >
                <CartesianGrid
                  vertical={false}
                  stroke="var(--color-border-subtle)"
                  strokeDasharray="3 3"
                />
                <XAxis
                  dataKey="label"
                  minTickGap={28}
                  fontSize={11}
                  tickLine={false}
                  axisLine={false}
                  height={22}
                  tick={{ fill: 'var(--color-muted)' }}
                />
                <YAxis
                  allowDecimals={false}
                  tickCount={Math.min(5, Math.max(...points.map((p) => p.attached)) + 1)}
                  tickFormatter={fmt}
                  tickLine={false}
                  axisLine={false}
                  fontSize={11}
                  width={42}
                  tick={{ fill: 'var(--color-muted)' }}
                />
                <Tooltip content={<ChartTooltipContent formatter={(v) => fmt(Number(v))} />} />
                <Bar
                  dataKey="used"
                  stackId="runs"
                  fill={config.used.color}
                  stroke="var(--color-surface)"
                  strokeWidth={2}
                  isAnimationActive={false}
                />
                <Bar
                  dataKey="other"
                  stackId="runs"
                  fill={config.other.color}
                  radius={[2, 2, 0, 0]}
                  stroke="var(--color-surface)"
                  strokeWidth={2}
                  isAnimationActive={false}
                />
              </BarChart>
            </ChartContainer>
            <Stack direction="horizontal" gap="comfortable" justify="center">
              {Object.values(config).map((item) => (
                <Stack key={item.label} direction="horizontal" gap="snug" align="center">
                  <Stack
                    style={{
                      width: 8,
                      height: 8,
                      borderRadius: '50%',
                      background: item.color,
                    }}
                  />
                  <Text size="caption" color="muted">
                    {item.label}
                  </Text>
                </Stack>
              ))}
            </Stack>
          </Stack>
        </CardContent>
      </Card>
    </Stack>
  );
}
const views = ['Skills', 'Agents'].map((value) => ({ label: value, value }));

type Metric = 'name' | 'used' | 'rate' | 'calls';
const defaultOrder = { key: 'rate' as Metric, ascending: false };

export function BundleUsage({
  load,
  runHref,
}: {
  load: UsageLoader<HistoryQuery, UsageWindow>;
  runHref?: RunHref;
}) {
  const [period, setPeriod] = useState<Period>('30d');
  const [showAll, setShowAll] = useState(false);
  const [view, setView] = useState('Skills');
  const [order, setOrder] = useState(defaultOrder);
  const [filters, setFilters] = useState(initialHistory);
  const history = useRef<HTMLDivElement>(null);
  const wide = useFitsTable();
  const { data, status, pending, retry } = useUsage(load, period, filters);
  const rows = (data ? (view === 'Skills' ? data.skills : data.agents) : []).toSorted((a, b) => {
    const { key, ascending } = order;
    const delta =
      key === 'name'
        ? a.name.localeCompare(b.name)
        : key === 'rate'
          ? usageRate(a.used, a.attached) - usageRate(b.used, b.attached)
          : a[key] - b[key];
    return (ascending ? delta : -delta) || a.name.localeCompare(b.name);
  });
  const toggleLabel = showAll ? 'Show fewer' : 'Show all ' + rows.length;

  function updateHistory(change: Partial<HistoryQuery>) {
    setFilters((previous) => ({ ...previous, page: 0, ...change }));
  }
  function openHistory(selection: Partial<RunFilters>) {
    updateHistory({ agents: [], skills: [], invocations: [], query: '', ...selection });
    history.current?.focus({ preventScroll: true });
    history.current?.scrollIntoView({ block: 'start' });
  }
  if (status === 403)
    return (
      <EmptyState
        icon="lock"
        title="Bundle usage is restricted"
        description="Ask your administrator for access to usage metrics and run history."
      />
    );

  const shown = showAll ? rows : rows.slice(0, previewRows);
  const title = view === 'Skills' ? 'Skills in this bundle' : 'Agents with this bundle';
  const usedIn = view === 'Skills' ? 'Runs using skill' : 'Runs using bundle';
  const runsOf = (r: (typeof rows)[number]) =>
    openHistory(view === 'Skills' ? { skills: [r.key] } : { agents: [r.key] });
  const columns: DataTableColumn<(typeof rows)[number]>[] = [
    {
      id: 'name',
      header: view === 'Skills' ? 'Skill' : 'Agent',
      gridWidth: 'minmax(0, 1.4fr)',
      minWidth: '12rem',
      sortable: true,
      sortAccessor: (r) => r.name,
      cell: (r) => (
        <Text size="supporting" weight="emphasis" truncate title={r.name}>
          {r.name}
        </Text>
      ),
    },
    {
      id: 'used',
      header: usedIn,
      align: 'right',
      gridWidth: '11rem',
      sortable: true,
      sortAccessor: (r) => r.used,
      cell: (r) => (
        <Text size="supporting" tabular>
          {fmt(r.used)} of {fmt(r.attached)}
        </Text>
      ),
    },
    {
      id: 'rate',
      header: 'Usage rate',
      gridWidth: 'minmax(0, 1fr)',
      minWidth: '10rem',
      sortable: true,
      sortAccessor: (r) => usageRate(r.used, r.attached),
      cell: (r) => (
        <Stack direction="horizontal" align="center" gap="snug">
          <Stack grow>
            <Progress
              label={r.name + ' usage rate'}
              max={r.attached || 1}
              value={r.used}
              size="sm"
            />
          </Stack>
          <Text tabular size="supporting">
            {formatRate(r.used, r.attached)}
          </Text>
        </Stack>
      ),
    },
    {
      id: 'calls',
      header: 'Calls',
      align: 'right',
      gridWidth: '7rem',
      sortable: true,
      sortAccessor: (r) => r.calls,
      cell: (r) => (
        <Text size="supporting" tabular>
          {fmt(r.calls)}
        </Text>
      ),
    },
  ];
  const viewControl = (
    <SegmentedControl
      aria-label="View"
      options={views}
      value={view}
      onChange={(v) => {
        setView(v);
        setOrder(defaultOrder);
        setShowAll(false);
      }}
    />
  );
  // Below the list, as in the other cards.
  const more = rows.length > previewRows && (
    <Stack align="start">
      <Button
        size="sm"
        variant="ghost"
        aria-expanded={showAll}
        aria-label={toggleLabel + ' ' + view.toLowerCase()}
        onClick={() => setShowAll(!showAll)}
      >
        {toggleLabel}
        <Icon name={showAll ? 'chevron-up' : 'chevron-down'} size="xs" label="" />
      </Button>
    </Stack>
  );

  return (
    <Stack gap="comfortable">
      <UsagePeriod
        buckets={data?.buckets}
        loading={!data && status === null}
        period={period}
        onChange={(next) => {
          setPeriod(next);
          setFilters(initialHistory);
        }}
      />
      {!data ? (
        status === null ? (
          <BundleUsageSkeleton view={view} />
        ) : (
          <UsageFailed status={status} retry={retry} />
        )
      ) : !data.total.attached ? (
        <EmptyState
          icon="activity"
          title="No runs with this bundle attached"
          description="Try a longer date range."
        />
      ) : (
        <>
          <Summary
            data={data}
            period={period}
            inspect={(mode) => openHistory({ invocations: [mode] })}
          />
          <Stack gap="snug">
            {wide ? (
              <DataTable
                // A change of view starts from the default order again.
                key={view}
                data={shown}
                columns={columns}
                getRowKey={(r) => r.key}
                noun="rows"
                columnToggle={false}
                defaultSortId={defaultOrder.key}
                defaultSortDir="desc"
                // The rows are sorted here, before the first few are cut off.
                onSortChange={(id, dir) =>
                  setOrder({ key: id as Metric, ascending: dir === 'asc' })
                }
                onRowClick={runsOf}
                rowLabel={(r) => 'View runs for ' + r.name}
                toolbarTitle={<Text weight="emphasis">{title}</Text>}
                toolbarActions={viewControl}
              />
            ) : (
              <UsageSection wide={false} title={title} actions={viewControl}>
                <RecordCardList>
                  {shown.map((r) => (
                    <RecordCard
                      key={r.key}
                      title={r.name}
                      label={'View runs for ' + r.name}
                      onClick={() => runsOf(r)}
                      fields={[
                        { label: 'Used in', value: `${fmt(r.used)} of ${fmt(r.attached)} runs` },
                        { label: 'Usage rate', value: formatRate(r.used, r.attached) },
                        { label: 'Calls', value: fmt(r.calls) },
                      ]}
                    />
                  ))}
                </RecordCardList>
              </UsageSection>
            )}
            {more}
          </Stack>
          <Stack ref={history} tabIndex={-1}>
            <RunHistory
              data={data}
              filters={filters}
              pending={pending}
              error={status !== null}
              retry={retry}
              runHref={runHref}
              onChange={updateHistory}
              onPage={(page) => {
                updateHistory({ page });
                history.current?.scrollIntoView({ block: 'start' });
              }}
            />
          </Stack>
        </>
      )}
    </Stack>
  );
}
