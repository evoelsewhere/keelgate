'use client';

/** @tier 3 — skills/bundles/[bundle]-scoped. Expand a run to inspect each attached skill. */
import { useState } from 'react';
import {
  Button,
  DataTable,
  type DataTableColumn,
  type DataTableServerFilter,
  Grid,
  Icon,
  Stack,
  Skeleton,
  Text,
} from '@keelgate/hades';
import { fmtNum as fmt } from '@keelgate/utils';
import { LocalTime, RecordCard, RecordCardList, useFitsTable } from '@keelgate/components';
import { NewTabLink } from '@keelgate/components/links';
import { fmtDateTime } from '@keelgate/utils';
import { UsagePager, UsageSearch } from '../../../_components/usage-controls';
import { usageCount } from '../../../_components/usage-format';
import {
  type RunHref,
  pageSize,
  invocationOptions,
  type UsageWindow,
  type RunFilters,
  type HistoryQuery,
} from '../../../_types/usage';
import { HistoryError } from '../../../_components/history-error';
import { UsageSection } from '../../../_components/usage-section';
import { APP_ROUTES } from '@keelgate/lib/routing';

/** When a run started, in the reader\u2019s own time. */
const Started = ({ at }: { at: number }) => (
  <LocalTime at={new Date(at).toISOString()} format={fmtDateTime} />
);
/** The one skill a run used by name, several by their number. */
const skillsUsed = ({ skills }: { skills: { name: string }[] }) =>
  skills.length > 1 ? skills.length + ' skills' : (skills[0]?.name ?? 'None');

type Run = UsageWindow['runs'][number];
type Props = {
  data: UsageWindow;
  runHref?: RunHref;
  pending: boolean;
  error: boolean;
  retry: () => void;
  filters: HistoryQuery;
  onChange: (changes: Partial<HistoryQuery>) => void;
  onPage: (n: number) => void;
};

function SkillCalls({ href, used }: { href: string; used: Run['skills'] }) {
  return (
    <Stack
      direction="horizontal"
      align="start"
      gap="comfortable"
      paddingBlock="snug"
      paddingInline="comfortable"
    >
      <Stack grow>
        {used.length ? (
          <Grid cols={{ base: 1, lg: 2 }} gap="snug">
            {used.map(({ key, name, count }) => (
              <Stack key={key} direction="horizontal" align="center" gap="snug">
                <Text size="supporting" truncate title={name}>
                  {name}
                </Text>
                <Stack noWrap>
                  <Text tabular size="caption" color="muted">
                    {usageCount(count, 'call')}
                  </Text>
                </Stack>
              </Stack>
            ))}
          </Grid>
        ) : (
          <Text size="supporting" color="muted">
            No skill calls recorded.
          </Text>
        )}
      </Stack>
      <Button asChild variant="ghost" size="xs">
        <NewTabLink href={href}>
          Open run
          <Icon name="external-link" size="2xs" label="" />
        </NewTabLink>
      </Button>
    </Stack>
  );
}

export function RunHistory({
  data,
  pending,
  error,
  retry,
  filters,
  onChange,
  onPage,
  runHref,
}: Props) {
  const [open, setOpen] = useState('');
  const wide = useFitsTable();
  const { page, query, sort, dir } = filters;
  function change(changes: Partial<HistoryQuery>) {
    setOpen('');
    onChange(changes);
  }
  function toggle(field: keyof RunFilters, value: string) {
    const current = filters[field];
    change({
      [field]: current.includes(value)
        ? current.filter((item) => item !== value)
        : [...current, value],
    });
  }
  const choices = {
    agents: data.agents,
    skills: data.skills,
    invocations: invocationOptions.map(({ label: name }) => ({ key: name, name })),
  };
  function filter(field: keyof RunFilters): DataTableServerFilter {
    const values = choices[field].map(({ key, name }) => ({ label: name, value: key }));
    if (field !== 'invocations') values.sort((a, b) => a.label.localeCompare(b.label));
    return {
      mode: 'server',
      searchable: field !== 'invocations',
      options: values,
      selected: new Set(filters[field]),
      onToggle: (value) => toggle(field, value),
      onClear: () => change({ [field]: [] }),
    };
  }
  const active = (['agents', 'skills', 'invocations'] as const).flatMap((field) =>
    filters[field].map((value) => ({
      field,
      value,
      label: choices[field].find((entry) => entry.key === value)?.name ?? value,
    })),
  );
  const columns: DataTableColumn<Run>[] = [
    {
      id: 'id',
      header: 'Run',
      gridWidth: '94px',
      cell: (run) => (
        <Stack direction="horizontal" align="center" gap="snug">
          <Icon name={open === run.id ? 'chevron-down' : 'chevron-right'} size="xs" />
          <Text mono size="supporting" truncate title={run.id}>
            #{run.id.slice(0, 8)}
          </Text>
        </Stack>
      ),
    },
    {
      id: 'at',
      header: 'Started',
      gridWidth: '132px',
      sortable: true,
      sortAccessor: (run) => run.at,
      cell: (run) => (
        <Text size="supporting">
          <Started at={run.at} />
        </Text>
      ),
    },
    {
      id: 'agent',
      header: 'Agent',
      gridWidth: '1fr',
      minWidth: '104px',
      filter: filter('agents'),
      cell: (run) => (
        <Text truncate size="supporting" title={run.agent}>
          {run.agent}
        </Text>
      ),
    },
    {
      id: 'skills',
      header: 'Skills used',
      gridWidth: '1.25fr',
      minWidth: '132px',
      filter: filter('skills'),
      cell: (run) => (
        <Text size="supporting" truncate title={run.skills.map((s) => s.name).join(', ')}>
          {skillsUsed(run)}
        </Text>
      ),
    },
    {
      id: 'calls',
      header: 'Calls',
      align: 'right',
      gridWidth: '147px',
      sortable: true,
      sortAccessor: (run) => run.calls,
      filter: filter('invocations'),
      cell: (run) => (
        <Text tabular size="supporting">
          {fmt(run.calls)}
        </Text>
      ),
    },
  ];

  const chips = active.map(({ field, value, label }) => (
    <Button
      key={field + value}
      size="xs"
      variant="accent-outline"
      aria-label={'Remove ' + label}
      onClick={() => toggle(field, value)}
    >
      <Text size="caption" truncate title={label} style={{ maxWidth: 180 }}>
        {label}
      </Text>
      <Icon name="close" size="xs" />
    </Button>
  ));
  const search = (
    <Stack
      direction={{ base: 'vertical', md: 'horizontal' }}
      {...(wide && { align: 'center' as const })}
      gap="snug"
    >
      <UsageSearch
        label="Search by run ID"
        value={query}
        wide={wide}
        onChange={(value) => change({ query: value })}
      />
      {(active.length > 0 || query) && (
        <Stack direction="horizontal">
          <Button
            size="sm"
            variant="ghost"
            onClick={() => change({ query: '', skills: [], agents: [], invocations: [] })}
          >
            Reset
          </Button>
        </Stack>
      )}
    </Stack>
  );
  const count = pending ? 'Loading…' : error ? null : usageCount(data.matches, 'run');

  // Where the columns do not fit, a row per run; a press shows the skills it used.
  const rows = (
    <UsageSection
      wide={false}
      title="Run history"
      {...(count !== null && { description: count })}
      actions={
        <Stack gap="snug">
          {search}
          {chips.length > 0 && (
            <Stack direction="horizontal" gap="snug" wrap>
              {chips}
            </Stack>
          )}
        </Stack>
      }
    >
      {error ? (
        <HistoryError retry={retry} />
      ) : pending ? (
        <Stack role="status" aria-label="Loading run history" padding="comfortable">
          <Skeleton shape="block" size="xl" />
        </Stack>
      ) : data.runs.length === 0 ? (
        <Stack padding="comfortable">
          <Text size="supporting" color="muted">
            No runs match these filters.
          </Text>
        </Stack>
      ) : (
        <RecordCardList>
          {data.runs.map((run) => (
            <RecordCard
              key={run.id}
              title={run.agent}
              subtitle={
                <Text size="caption" color="muted">
                  #{run.id.slice(0, 8)}, <Started at={run.at} />
                </Text>
              }
              label={'Run ' + run.id}
              expanded={open === run.id}
              onClick={() => setOpen(open === run.id ? '' : run.id)}
              fields={[
                { label: 'Skills used', value: skillsUsed(run) },
                { label: 'Calls', value: fmt(run.calls) },
              ]}
              footer={
                open === run.id ? (
                  <Stack onClick={(e) => e.stopPropagation()}>
                    <SkillCalls
                      href={runHref?.(run) ?? APP_ROUTES.agents.run(run.agent_slug, run.id)}
                      used={run.skills}
                    />
                  </Stack>
                ) : undefined
              }
            />
          ))}
        </RecordCardList>
      )}
    </UsageSection>
  );

  return (
    <Stack gap="none">
      {!wide ? (
        rows
      ) : (
        <DataTable
          noun="Run history"
          data={pending || error ? [] : data.runs}
          bodyState={
            error ? (
              <HistoryError retry={retry} />
            ) : pending ? (
              <Stack role="status" aria-label="Loading run history" padding="comfortable">
                <Skeleton shape="block" size="xl" />
              </Stack>
            ) : undefined
          }
          columns={columns}
          columnToggle={false}
          getRowKey={(run) => run.id}
          rowLabel={(run) => 'Run ' + run.id}
          expandedKeys={new Set([open])}
          onExpandedChange={(id, expanded) => setOpen(expanded ? id : '')}
          renderExpanded={(run) => (
            <SkillCalls
              href={runHref?.(run) ?? APP_ROUTES.agents.run(run.agent_slug, run.id)}
              used={run.skills}
            />
          )}
          defaultSortId={sort}
          defaultSortDir={dir}
          onSortChange={(id, dir) => change({ sort: id === 'calls' ? 'calls' : 'at', dir })}
          emptyMessage="No runs match these filters."
          filteredEmptyMessage="No runs match these filters."
          toolbarTitle={
            <Stack gap="none">
              <Text weight="emphasis">Run history</Text>
              <Text size="caption" color="muted">
                {count}
              </Text>
            </Stack>
          }
          quickFilters={chips}
          toolbarActions={search}
        />
      )}
      {!pending && !error && data.matches > 0 && (
        <UsagePager
          from={page * pageSize + 1}
          to={page * pageSize + data.runs.length}
          total={data.matches}
          {...(page > 0 && {
            onPrevious: () => {
              setOpen('');
              onPage(page - 1);
            },
          })}
          {...((page + 1) * pageSize < data.matches && {
            onNext: () => {
              setOpen('');
              onPage(page + 1);
            },
          })}
        />
      )}
    </Stack>
  );
}
