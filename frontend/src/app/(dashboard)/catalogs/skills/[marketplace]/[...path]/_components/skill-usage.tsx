'use client';

/** @tier 3 — skills-scoped. Skill adoption by agent and bundle. */
import { useRef, useState } from 'react';
import {
  Button,
  DataTable,
  EmptyState,
  Grid,
  Icon,
  InlineSelect,
  MetricStrip,
  Progress,
  SegmentedControl,
  Skeleton,
  Stack,
  Text,
  type DataTableColumn,
} from '@keelgate/hades';
import { fmtNum as format } from '@keelgate/utils';
import { RecordCard, RecordCardList, TimeAgo, useFitsTable } from '@keelgate/components';
import type { SkillUsageTotals } from '@keelgate/shared/api';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { formatRate, usageCount } from '../../../../_components/usage-format';
import { HistoryError } from '../../../../_components/history-error';
import { useUsage } from '../../../../_components/use-usage';
import { UsageSection } from '../../../../_components/usage-section';
import {
  UsageFailed,
  UsagePager,
  UsagePeriod,
  UsageSearch,
} from '../../../../_components/usage-controls';
import type { Period } from '../../../../../agents/_lib/spend';
import {
  pageSize,
  skillOutcomes,
  type UsageLoader,
  type SkillHistoryQuery,
  type SkillUsageRun,
  type SkillUsageWindow,
} from '../../../../_types/usage';

const options = (labels: string[]) => labels.map((label) => ({ label, value: label }));

type Group = SkillUsageWindow['agents'][number];

function statusOf(run: SkillUsageRun) {
  if (!run.commit) return 'Not delivered';
  return run.calls ? 'Used' : 'No use recorded';
}

const callsOf = (run: SkillUsageRun) => (run.calls ? format(run.calls) : statusOf(run));

function RunEvidence({ run }: { run: SkillUsageRun }) {
  return (
    <Stack
      direction="horizontal"
      align="center"
      gap="comfortable"
      paddingBlock="snug"
      paddingInline="comfortable"
      wrap
    >
      <Text size="supporting" mono>
        {run.name}
      </Text>
      <Text size="caption" color="subtle">
        {run.marketplace} {run.commit?.slice(0, 7)}
      </Text>
      <Text size="supporting">{run.calls ? usageCount(run.calls, 'call') : statusOf(run)}</Text>
      {run.agent_slug && (
        <Button asChild variant="ghost" size="xs">
          <a
            href={APP_ROUTES.agents.run(run.agent_slug, run.id)}
            target="_blank"
            rel="noopener noreferrer"
          >
            Open run
            <Icon name="external-link" size="2xs" label="" />
          </a>
        </Button>
      )}
    </Stack>
  );
}

function UsageSummary({ total }: { total: SkillUsageTotals }) {
  const { attached, used, calls } = total;
  return (
    <MetricStrip
      aria-label="Skill usage figures"
      metrics={[
        {
          id: 'rate',
          label: 'Usage rate',
          value: formatRate(used, attached),
          hint: format(used) + ' of ' + usageCount(attached, 'run'),
        },
        { id: 'attached', label: 'Runs with skill', value: format(attached) },
        { id: 'calls', label: 'Skill calls', value: format(calls) },
      ]}
    />
  );
}

const initialFilters: SkillHistoryQuery = {
  page: 0,
  query: '',
  outcome: 'All runs',
  agent: '',
  bundle: '',
};

export function SkillUsage({ load }: { load: UsageLoader<SkillHistoryQuery, SkillUsageWindow> }) {
  const [period, setPeriod] = useState<Period>('30d');
  const [group, setGroup] = useState('Agent');
  const [filters, setFilters] = useState(initialFilters);
  const [selected, setSelected] = useState('');
  const history = useRef<HTMLDivElement>(null);
  const wide = useFitsTable();
  const { data, status, pending, retry } = useUsage(load, period, filters);
  const { query, outcome, page } = filters;
  const offset = page * pageSize;
  function change(changes: Partial<SkillHistoryQuery>) {
    setSelected('');
    setFilters((previous) => ({ ...previous, page: 0, ...changes }));
  }
  if (status === 403)
    return (
      <EmptyState
        icon="lock"
        title="Skill usage is restricted"
        description="Ask your administrator for access to usage metrics and run history."
      />
    );
  const periodRow = (
    <UsagePeriod
      buckets={data?.buckets}
      loading={!data && status === null}
      period={period}
      onChange={(next) => {
        setPeriod(next);
        setSelected('');
        setFilters(initialFilters);
      }}
    />
  );
  if (!data || !data.total.attached)
    return (
      <Stack gap="comfortable">
        {periodRow}
        {data ? (
          <EmptyState
            icon="activity"
            title="No runs with this skill attached"
            description="Try a longer date range."
          />
        ) : status !== null ? (
          <UsageFailed status={status} retry={retry} />
        ) : (
          <Stack role="status" aria-label="Loading skill usage" gap="comfortable">
            <Grid cols={{ base: 1, sm: 3 }} gap="comfortable">
              {[0, 1, 2].map((id) => (
                <Skeleton key={id} shape="block" size="xl" />
              ))}
            </Grid>
            <Skeleton shape="block" size="xl" />
            <Skeleton shape="block" size="xl" />
          </Stack>
        )}
      </Stack>
    );

  const groups = group === 'Agent' ? data.agents : data.bundles;
  const field = group === 'Agent' ? 'agent' : 'bundle';
  const filter = filters[field];
  const focus = groups.find((entry) => entry.key === filter);
  const { matches, runs } = data;
  const ready = !pending && status === null;

  // A press narrows the run history to the row and moves there; a second one undoes it.
  function narrow(key: string) {
    const narrowing = filter !== key;
    change({ [field]: narrowing ? key : '' });
    if (!narrowing) return;
    history.current?.focus({ preventScroll: true });
    history.current?.scrollIntoView?.({ block: 'start' });
  }
  const narrowLabel = (g: Group) =>
    (filter === g.key ? 'Show all runs, not only ' : 'Show the runs of ') + g.name;

  const groupControl = (
    <SegmentedControl
      aria-label="Group by"
      options={options(['Agent', 'Bundle'])}
      value={group}
      onChange={(value) => {
        setGroup(value);
        change({ agent: '', bundle: '' });
      }}
    />
  );
  const lastUsed = (latest: string | null | undefined) =>
    latest ? (
      <Text size="caption" color="subtle">
        Last used <TimeAgo at={latest} />
      </Text>
    ) : null;

  const groupColumns: DataTableColumn<Group>[] = [
    {
      id: 'name',
      header: group,
      gridWidth: 'minmax(0, 1.6fr)',
      minWidth: '12rem',
      wrap: true,
      cell: (g) => (
        <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
          <Icon name={filter === g.key ? 'chevron-down' : 'chevron-right'} size="xs" label="" />
          <Stack gap="none" minWidth="none">
            <Text size="supporting" weight="emphasis" truncate title={g.name}>
              {g.name}
            </Text>
            {lastUsed(g.latest)}
          </Stack>
        </Stack>
      ),
    },
    {
      id: 'attached',
      header: 'Attached runs',
      align: 'right',
      gridWidth: '8rem',
      cell: (g) => <Text tabular>{format(g.attached)}</Text>,
    },
    {
      id: 'used',
      header: 'Runs with use',
      align: 'right',
      gridWidth: '8rem',
      cell: (g) => <Text tabular>{format(g.used)}</Text>,
    },
    {
      id: 'rate',
      header: 'Usage rate',
      gridWidth: 'minmax(0, 1fr)',
      minWidth: '9rem',
      cell: (g) => (
        <Stack direction="horizontal" align="center" gap="snug">
          <Stack grow>
            <Progress size="sm" label={g.name + ' usage'} max={g.attached || 1} value={g.used} />
          </Stack>
          <Text size="supporting" tabular>
            {formatRate(g.used, g.attached)}
          </Text>
        </Stack>
      ),
    },
    {
      id: 'calls',
      header: 'Calls',
      align: 'right',
      gridWidth: '6rem',
      cell: (g) => <Text tabular>{format(g.calls)}</Text>,
    },
  ];

  const runColumns: DataTableColumn<SkillUsageRun>[] = [
    {
      id: 'run',
      header: 'Run',
      gridWidth: 'minmax(0, 1.6fr)',
      minWidth: '12rem',
      cell: (run) => (
        <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
          <Icon name={selected === run.id ? 'chevron-down' : 'chevron-right'} size="xs" label="" />
          <Text size="supporting" truncate title={run.title}>
            {run.title}
          </Text>
        </Stack>
      ),
    },
    {
      id: 'agent',
      header: 'Agent',
      gridWidth: 'minmax(0, 1fr)',
      minWidth: '9rem',
      cell: (run) => (
        <Text size="supporting" truncate title={run.agent}>
          {run.agent}
        </Text>
      ),
    },
    {
      id: 'bundle',
      header: 'Bundle',
      gridWidth: 'minmax(0, 1fr)',
      minWidth: '9rem',
      cell: (run) => (
        <Text size="supporting" truncate title={run.bundles.join(', ')}>
          {run.bundles.join(', ') || 'None'}
        </Text>
      ),
    },
    {
      id: 'calls',
      header: 'Calls',
      gridWidth: '9rem',
      cell: (run) => <Text size="supporting">{callsOf(run)}</Text>,
    },
  ];

  const title = focus ? `Runs of ${focus.name}` : 'Run history';
  const count = pending ? 'Loading…' : !ready ? undefined : usageCount(matches, 'run');
  const controls = (
    <Stack
      direction={{ base: 'vertical', md: 'horizontal' }}
      {...(wide && { align: 'center' as const })}
      gap="snug"
    >
      <UsageSearch
        label="Search runs or agents"
        value={query}
        wide={wide}
        onChange={(value) => change({ query: value })}
      />
      <Stack direction="horizontal" align="center" gap="snug">
        <InlineSelect
          aria-label="Filter runs"
          value={outcome}
          options={options(['All runs', ...skillOutcomes.map(({ label }) => label)])}
          onValueChange={(value) => change({ outcome: value })}
        />
        {(filter || query || outcome !== 'All runs') && (
          <Button variant="outline" size="sm" onClick={() => change(initialFilters)}>
            Reset
          </Button>
        )}
      </Stack>
    </Stack>
  );
  const failedOrPending =
    status !== null ? (
      <HistoryError retry={retry} />
    ) : pending ? (
      <Stack role="status" aria-label="Loading run history" padding="comfortable">
        <Skeleton shape="block" size="xl" />
      </Stack>
    ) : undefined;
  const pager = ready && matches > pageSize && (
    <UsagePager
      from={offset + 1}
      to={Math.min(matches, offset + pageSize)}
      total={matches}
      {...(offset > 0 && { onPrevious: () => change({ page: page - 1 }) })}
      {...(offset + pageSize < matches && { onNext: () => change({ page: page + 1 }) })}
    />
  );
  const none = 'No runs match these filters.';

  return (
    <Stack gap="comfortable">
      {periodRow}
      <UsageSummary total={data.total} />

      {wide ? (
        <DataTable
          // The first column's header follows the grouping.
          key={group}
          data={groups}
          columns={groupColumns}
          getRowKey={(g) => g.key}
          noun="rows"
          columnToggle={false}
          onRowClick={(g) => narrow(g.key)}
          rowLabel={narrowLabel}
          toolbarTitle={<Text weight="emphasis">Skill usage</Text>}
          toolbarActions={groupControl}
        />
      ) : (
        <UsageSection wide={false} title="Skill usage" actions={groupControl}>
          <RecordCardList>
            {groups.map((g) => (
              <RecordCard
                key={g.key}
                title={g.name}
                subtitle={lastUsed(g.latest)}
                label={narrowLabel(g)}
                onClick={() => narrow(g.key)}
                fields={[
                  { label: 'Used in', value: `${format(g.used)} of ${format(g.attached)} runs` },
                  { label: 'Usage rate', value: formatRate(g.used, g.attached) },
                  { label: 'Calls', value: format(g.calls) },
                ]}
              />
            ))}
          </RecordCardList>
        </UsageSection>
      )}

      <Stack ref={history} tabIndex={-1} gap="none">
        {wide ? (
          <DataTable
            data={ready ? runs : []}
            columns={runColumns}
            getRowKey={(run) => run.id}
            noun="runs"
            columnToggle={false}
            bodyState={failedOrPending}
            rowLabel={(run) => run.title}
            expandedKeys={new Set([selected])}
            onExpandedChange={(id, open) => setSelected(open ? id : '')}
            renderExpanded={(run) => <RunEvidence run={run} />}
            emptyMessage={none}
            toolbarTitle={
              <Stack gap="none">
                <Text weight="emphasis">{title}</Text>
                {count !== undefined && (
                  <Text size="caption" color="muted">
                    {count}
                  </Text>
                )}
              </Stack>
            }
            toolbarActions={controls}
          />
        ) : (
          <UsageSection
            wide={false}
            title={title}
            {...(count !== undefined && { description: count })}
            actions={controls}
          >
            {failedOrPending ??
              (runs.length === 0 ? (
                <Text size="supporting" color="muted">
                  {none}
                </Text>
              ) : (
                <RecordCardList>
                  {runs.map((run) => (
                    <RecordCard
                      key={run.id}
                      title={run.title}
                      subtitle={run.agent}
                      label={run.title}
                      expanded={selected === run.id}
                      onClick={() => setSelected(selected === run.id ? '' : run.id)}
                      fields={[
                        { label: 'Bundles', value: run.bundles.join(', ') || 'None' },
                        { label: 'Calls', value: callsOf(run) },
                      ]}
                      footer={
                        selected === run.id ? (
                          <Stack onClick={(e) => e.stopPropagation()}>
                            <RunEvidence run={run} />
                          </Stack>
                        ) : undefined
                      }
                    />
                  ))}
                </RecordCardList>
              ))}
          </UsageSection>
        )}
        {pager}
      </Stack>
    </Stack>
  );
}
