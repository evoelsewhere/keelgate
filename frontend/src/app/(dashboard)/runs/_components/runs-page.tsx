'use client';

/**
 * @tier 3 — runs-scoped. The Runs tab: how many runs wait, run and failed, and every run the viewer
 * can see, newest first, filtered on the server and kept live by the run stream. A table from
 * 1100 px, one stacked row per run below it.
 */

import { useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react';
import Link from 'next/link';
import { useRouter, useSearchParams } from 'next/navigation';
import {
  Alert,
  Badge,
  Button,
  Callout,
  DataTable,
  EmptyState,
  Icon,
  MetricStrip,
  NativeSelect,
  SegmentedControl,
  Skeleton,
  Stack,
  Text,
  type DataTableColumn,
} from '@keelgate/hades';
import {
  AgentAvatar,
  PageHeader,
  RUN_STATE_DISPLAY,
  RunSourceChips,
  RunStateIcon,
  StarterMark,
  useFitsTable,
} from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { fetchAgentTypes } from '../../agents/_services/agents-api';
import {
  indexAgentTypes,
  runTitle,
  shortRelativeTime,
  toRunRow,
  type AgentTypeRow,
  type RunRow,
} from '../../agents/_types';
import { useRunCounts, type RunCounts } from '../_hooks/use-run-counts';
import { useRunsFeed, type InitialRunsPage } from '../_hooks/use-runs-feed';
import {
  DEFAULT_RUN_FILTERS,
  QUICK_FILTERS,
  RUN_SOURCES,
  RUN_URL_KEYS,
  runFigures,
  runFiltersFromUrl,
  runFiltersToUrl,
  type QuickFilter,
  type RunFilters,
  type RunSourceFilter,
} from '../_types';

/** How long typing pauses before the search goes to the server. */
const SEARCH_DEBOUNCE_MS = 300;

const titleOf = (r: RunRow) => runTitle(r).text;

/** The state in words. A run its budget stopped says so. */
const stateLabel = (state: string) =>
  state === 'budget_exhausted' ? 'Stopped at budget' : (RUN_STATE_DISPLAY[state]?.label ?? state);

/** A run row, marked fresh when it was created while the page was open. */
type Row = RunRow & { fresh: boolean };

/** The state's icon. The words beside it name the state, so assistive technology skips it. */
function StateIcon({ state }: { state: string }) {
  return (
    <Stack aria-hidden shrink>
      <RunStateIcon state={state} />
    </Stack>
  );
}

/** The title in the row's emphasis, or muted when the run has no summary to show. */
function RunTitle({ run, lines }: { run: Row; lines: 1 | 2 }) {
  const title = runTitle(run);
  return (
    <Text
      size="supporting"
      weight={title.known ? 'emphasis' : 'regular'}
      color={title.known ? 'foreground' : 'subtle'}
      title={title.text}
      {...(lines === 1 ? { truncate: true } : { style: CLAMP_2 })}
    >
      {title.text}
    </Text>
  );
}

/** Ends text at its second line with an ellipsis. */
const CLAMP_2 = {
  display: '-webkit-box',
  WebkitLineClamp: 2,
  WebkitBoxOrient: 'vertical',
  overflow: 'hidden',
} as const;

function NewBadge() {
  return (
    <Badge variant="default" size="sm">
      New
    </Badge>
  );
}

/** The agent a run belongs to: its avatar and name. A long name ends in an ellipsis. */
function AgentName({ run }: { run: Row }) {
  return (
    <Stack direction="horizontal" align="center" gap="tight" minWidth="none">
      <AgentAvatar slug={run.agentTypeSlug} size={20} />
      <Text as="span" size="caption" color="muted" truncate title={run.agentTypeName}>
        {run.agentTypeName}
      </Text>
    </Stack>
  );
}

/** How long ago the run started, with the date and time as its tooltip. */
function Started({ run }: { run: Row }) {
  const at = run.startedAt ?? run.createdAt;
  // The server does not know the reader's locale or time zone, so the tooltip is set in the browser.
  const mounted = useSyncExternalStore(
    subscribeNothing,
    () => true,
    () => false,
  );
  return (
    <Text
      size="caption"
      color="muted"
      tabular
      {...(mounted && { title: new Date(at).toLocaleString() })}
    >
      {shortRelativeTime(at)}
    </Text>
  );
}

const subscribeNothing = () => () => {};

/** The same run on a narrow screen: the title first, then its state, agent, source and starter. */
function RunStack({ run }: { run: Row }) {
  return (
    <Stack direction="horizontal" align="start" gap="cozy" grow minWidth="none">
      <StateIcon state={run.state} />
      <Stack gap="snug" grow minWidth="none">
        <Stack direction="horizontal" align="start" justify="between" gap="snug">
          <Stack grow minWidth="none">
            <RunTitle run={run} lines={2} />
          </Stack>
          <Stack shrink>
            <Started run={run} />
          </Stack>
        </Stack>
        <Stack direction="horizontal" align="center" gap="snug" minWidth="none" wrap>
          <Text as="span" size="caption">
            {stateLabel(run.state)}
          </Text>
          <AgentName run={run} />
          {run.fresh && <NewBadge />}
          <RunSourceChips sources={run.sources} max={1} />
          <Stack grow />
          <StarterMark row={run} />
        </Stack>
      </Stack>
    </Stack>
  );
}

/** From 1100 px: one column for each thing a person scans the list for. */
const TABLE_COLUMNS: DataTableColumn<Row>[] = [
  {
    id: 'status',
    header: 'Status',
    gridWidth: '9.5rem',
    // The longest state, "Stopped at budget", needs the whole column.
    minWidth: '9.5rem',
    cell: (r) => (
      <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
        <StateIcon state={r.state} />
        <Text as="span" size="supporting" truncate>
          {stateLabel(r.state)}
        </Text>
      </Stack>
    ),
  },
  {
    id: 'run',
    header: 'Run',
    gridWidth: 'minmax(0, 1fr)',
    minWidth: '13rem',
    cell: (r) => (
      <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
        <Stack minWidth="none">
          <RunTitle run={r} lines={1} />
        </Stack>
        {r.fresh && <NewBadge />}
      </Stack>
    ),
  },
  {
    id: 'agent',
    header: 'Agent',
    gridWidth: '11rem',
    minWidth: '8rem',
    cell: (r) => <AgentName run={r} />,
  },
  {
    id: 'source',
    header: 'Source',
    gridWidth: '9rem',
    minWidth: '7rem',
    cell: (r) => (
      // The row keeps the chips as wide as their labels, at the left of the column.
      <Stack direction="horizontal" minWidth="none">
        <RunSourceChips sources={r.sources} max={1} />
      </Stack>
    ),
  },
  { id: 'by', header: 'By', gridWidth: '3rem', cell: (r) => <StarterMark row={r} /> },
  {
    id: 'when',
    header: 'Started',
    gridWidth: '4rem',
    align: 'right',
    cell: (r) => <Started run={r} />,
  },
];

const STACKED_COLUMNS: DataTableColumn<Row>[] = [
  {
    id: 'run',
    header: 'Run',
    gridWidth: 'minmax(0, 1fr)',
    minWidth: '12rem',
    wrap: true,
    cell: (r) => <RunStack run={r} />,
  },
];

/** The figures that carry a hint once the counts are known. */
const HINTED: ReadonlySet<QuickFilter> = new Set(['waiting', 'active']);

/** The figures above the list. Each is a state filter; picking the selected one removes it. */
function RunFigures({
  counts,
  selected,
  onSelect,
}: {
  counts: RunCounts;
  selected: QuickFilter;
  onSelect: (quick: QuickFilter) => void;
}) {
  const loading = counts.status === 'loading';
  const figures = counts.stats ? runFigures(counts.stats) : null;
  return (
    <MetricStrip
      aria-label="Runs by state"
      loading={loading}
      metrics={QUICK_FILTERS.map(({ value, label }) => {
        // While loading, an empty hint holds the line the hint will take.
        const hint = loading && HINTED.has(value) ? ' ' : figures?.[value].hint;
        return {
          id: value,
          label,
          value: figures ? figures[value].value.toLocaleString() : '–',
          ...(hint !== undefined && { hint }),
          selected: selected === value,
          onSelect: () => onSelect(selected === value ? 'all' : value),
        };
      })}
    />
  );
}

function RunsLoading() {
  return (
    <Stack gap="none" role="status" aria-label="Loading runs" aria-busy="true">
      {Array.from({ length: 8 }, (_, i) => (
        <Stack key={i} justify="center" style={{ height: 44 }}>
          <Skeleton shape="block" width="full" size="md" />
        </Stack>
      ))}
    </Stack>
  );
}

/** The one action of the page, in its header and where there is no run yet. */
function StartWork() {
  return (
    <Button size="sm" asChild>
      <Link href={APP_ROUTES.chat}>
        <Icon name="play" size="xs" />
        Start work
      </Link>
    </Button>
  );
}

/** No run exists yet, so there is nothing to count or filter. */
function NoRuns() {
  return (
    <EmptyState
      icon="play-circle"
      title="No runs yet"
      description="Start work with an agent, or let a trigger start it."
      action={<StartWork />}
    />
  );
}

/** No rows: the first page failed, or the filters match nothing. */
function RunsEmpty({
  error,
  onRetry,
  onClearFilters,
}: {
  error: string | null;
  onRetry: () => void;
  onClearFilters: () => void;
}) {
  if (error !== null)
    return (
      <Stack role="alert">
        <EmptyState
          bare
          icon="triangle-alert"
          title="Runs did not load"
          description={error}
          action={
            <Button size="xs" variant="secondary" onClick={onRetry}>
              <Icon name="refresh-cw" size="2xs" />
              Try again
            </Button>
          }
        />
      </Stack>
    );
  return (
    <EmptyState
      bare
      icon="search-x"
      title="No runs match these filters"
      description="New runs that match appear here."
      action={
        <Button size="xs" variant="secondary" onClick={onClearFilters}>
          Clear filters
        </Button>
      }
    />
  );
}

/** `initialPage` is a first page the server read for the URL's filters, or null. */
export function RunsPage({ initialPage = null }: { initialPage?: InitialRunsPage | null }) {
  const router = useRouter();
  const table = useFitsTable();
  const params = useSearchParams();
  const [filters, setFilters] = useState<RunFilters>(() => runFiltersFromUrl(params));
  const [search, setSearch] = useState(filters.query);
  const [agentTypes, setAgentTypes] = useState<AgentTypeRow[]>([]);
  const [agentsError, setAgentsError] = useState(false);
  const feed = useRunsFeed(filters, initialPage);
  const counts = useRunCounts(feed);
  const urlQuery = runFiltersToUrl(filters).toString();

  // The filters live in the URL so back, reload and shared links restore them. A URL that moved
  // on its own (a link to bare /runs) resets the filters; the page's own writes do not.
  const inUrl = runFiltersToUrl(runFiltersFromUrl(params)).toString();
  const [seenUrl, setSeenUrl] = useState(inUrl);
  if (inUrl !== seenUrl) {
    setSeenUrl(inUrl);
    if (inUrl !== urlQuery) {
      const next = runFiltersFromUrl(params);
      setFilters(next);
      setSearch(next.query);
    }
  }
  useEffect(() => {
    if (urlQuery === inUrl) return;
    // Replace keeps typing out of the history; params the page does not own are kept. The
    // history API skips a server render of the route, whose first page the feed would not use.
    const next = new URLSearchParams(params.toString());
    RUN_URL_KEYS.forEach((k) => next.delete(k));
    new URLSearchParams(urlQuery).forEach((v, k) => next.set(k, v));
    const query = next.toString();
    window.history.replaceState(null, '', query ? `${APP_ROUTES.runs}?${query}` : APP_ROUTES.runs);
  }, [urlQuery, inUrl, params]);

  useEffect(() => {
    const timer = window.setTimeout(
      () => setFilters((f) => (f.query === search ? f : { ...f, query: search })),
      SEARCH_DEBOUNCE_MS,
    );
    return () => window.clearTimeout(timer);
  }, [search]);

  // The Agent select lists the agents the viewer can read; the runs carry their own names.
  useEffect(() => {
    void fetchAgentTypes().then(({ data, error }) => {
      setAgentTypes(data);
      setAgentsError(error !== null);
      // An agent from the URL that the viewer cannot read falls back to every agent.
      if (error === null)
        setFilters((f) =>
          f.agentTypeId && !data.some((a) => a.id === f.agentTypeId)
            ? { ...f, agentTypeId: null }
            : f,
        );
    });
  }, []);

  // A new page starts at its top, where the new runs bar shows. The first load is already there.
  const top = useRef<HTMLDivElement>(null);
  const shownPage = useRef(feed.pageIndex);
  useEffect(() => {
    if (shownPage.current === feed.pageIndex) return;
    shownPage.current = feed.pageIndex;
    top.current?.scrollIntoView?.({ block: 'start' });
  }, [feed.pageIndex]);

  const rows = useMemo(() => {
    const byId = indexAgentTypes(agentTypes);
    return feed.runs.map((r) => ({ ...toRunRow(r, byId), fresh: feed.liveIds.has(r.id) }));
  }, [feed.runs, feed.liveIds, agentTypes]);

  const filtered =
    filters.quick !== 'all' ||
    filters.mine ||
    filters.agentTypeId !== null ||
    filters.source !== null ||
    filters.query !== '';
  const showPager = feed.hasNewer || feed.hasOlder;
  const noRuns = !filtered && !feed.loading && feed.error === null && rows.length === 0;
  const reconnecting = feed.reconnecting && (
    <Callout variant="warning">
      <Text size="caption">Live updates stopped. Reconnecting.</Text>
    </Callout>
  );

  return (
    <Stack gap="comfortable" ref={top}>
      <PageHeader
        title="Runs"
        description="Work your agents are doing, newest first."
        primaryAction={<StartWork />}
      />
      {noRuns ? (
        <>
          {reconnecting}
          <NoRuns />
        </>
      ) : (
        <>
          <RunFigures
            counts={counts}
            selected={filters.quick}
            onSelect={(quick) => setFilters((f) => ({ ...f, quick }))}
          />
          {feed.error !== null && rows.length > 0 && (
            <Alert variant="error">
              <Icon name="triangle-alert" color="status-error" />
              <Stack grow>
                <Text size="caption" color="status-error">
                  {feed.error}
                </Text>
              </Stack>
              <Button variant="outline" size="xs" onClick={feed.retry}>
                Try again
              </Button>
            </Alert>
          )}
          {reconnecting}
          <Stack gap="cozy">
            {feed.freshCount > 0 && (
              <Stack direction="horizontal" justify="center">
                <Button size="xs" variant="outline" shape="pill" onClick={feed.showFresh}>
                  <Icon name="arrow-up" size="2xs" />
                  {feed.freshCount} new {feed.freshCount === 1 ? 'run' : 'runs'}
                </Button>
              </Stack>
            )}
            <DataTable
              data={rows}
              columns={table ? TABLE_COLUMNS : STACKED_COLUMNS}
              getRowKey={(r) => r.id}
              onRowClick={(r) =>
                router.push(APP_ROUTES.agents.run(r.agentTypeSlug, r.id, urlQuery))
              }
              rowLabel={(r) => `Open run ${titleOf(r)}`}
              noun="runs"
              hideHeader={!table}
              columnToggle={false}
              searchPlaceholder="Search runs…"
              searchQuery={search}
              onSearchChange={setSearch}
              bodyState={
                feed.loading ? (
                  <RunsLoading />
                ) : rows.length === 0 ? (
                  <RunsEmpty
                    error={feed.error}
                    onRetry={feed.retry}
                    onClearFilters={() => {
                      setSearch('');
                      setFilters(DEFAULT_RUN_FILTERS);
                    }}
                  />
                ) : undefined
              }
              quickFilters={
                <>
                  <SegmentedControl
                    aria-label="Whose runs"
                    value={filters.mine ? 'mine' : 'everyone'}
                    onChange={(whose) => setFilters((f) => ({ ...f, mine: whose === 'mine' }))}
                    options={[
                      { value: 'everyone', label: 'Everyone' },
                      { value: 'mine', label: 'Mine' },
                    ]}
                  />
                  {agentsError ? (
                    <Text size="caption" color="muted">
                      Could not load agents.
                    </Text>
                  ) : (
                    <Stack maxWidth="form-field-sm">
                      <NativeSelect
                        value={filters.agentTypeId ?? ''}
                        onChange={(e) =>
                          setFilters((f) => ({ ...f, agentTypeId: e.target.value || null }))
                        }
                        aria-label="Filter by agent"
                      >
                        <option value="">All agents</option>
                        {agentTypes.map((a) => (
                          <option key={a.id} value={a.id}>
                            {a.name}
                          </option>
                        ))}
                      </NativeSelect>
                    </Stack>
                  )}
                  <Stack maxWidth="form-field-sm">
                    <NativeSelect
                      value={filters.source ?? ''}
                      onChange={(e) =>
                        setFilters((f) => ({
                          ...f,
                          source: (e.target.value || null) as RunSourceFilter | null,
                        }))
                      }
                      aria-label="Filter by source"
                    >
                      <option value="">All sources</option>
                      {RUN_SOURCES.map((s) => (
                        <option key={s.value} value={s.value}>
                          {s.label}
                        </option>
                      ))}
                    </NativeSelect>
                  </Stack>
                </>
              }
            />
            {showPager && (
              <Stack direction="horizontal" align="center" gap="tight" justify="end">
                {feed.pageError !== null && (
                  <Text size="caption" color="status-error">
                    {feed.pageError}
                  </Text>
                )}
                <Button
                  variant="outline"
                  size="sm"
                  onClick={feed.newer}
                  disabled={!feed.hasNewer || feed.pageLoading}
                >
                  Newer
                </Button>
                <Button
                  variant="outline"
                  size="sm"
                  onClick={feed.older}
                  disabled={!feed.hasOlder || feed.pageLoading || feed.provisional}
                >
                  Older
                </Button>
              </Stack>
            )}
          </Stack>
        </>
      )}
    </Stack>
  );
}
