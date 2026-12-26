'use client';

/**
 * @tier 3 — runs-scoped. The Runs page: the runs that wait or run as cards, then every run the
 * viewer can see as a timeline by day, filtered on the server and kept live by the run stream. From
 * 1100 px the person, agent and source filters stand beside the timeline.
 */

import { useEffect, useMemo, useRef, useState } from 'react';
import Link from 'next/link';
import { useSearchParams } from 'next/navigation';
import { Alert, Button, Callout, EmptyState, Icon, Skeleton, Stack, Text } from '@keelgate/hades';
import { PageHeader, useFitsTable, useRunQueue } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { RunWithAttribution } from '@keelgate/shared/api';
import { fetchAgentTypes } from '../../agents/_services/agents-api';
import { indexAgentTypes, toRunRow, type AgentTypeRow } from '../../agents/_types';
import { useOpenRuns } from '../_hooks/use-open-runs';
import { handoffsOf, trailOf } from '../_lib/handoffs';
import { useRunCounts } from '../_hooks/use-run-counts';
import { useRunsFeed, type InitialRunsPage } from '../_hooks/use-runs-feed';
import {
  DEFAULT_RUN_FILTERS,
  RUN_URL_KEYS,
  isPastOnly,
  runFiltersFromUrl,
  runFiltersToUrl,
  type RunFilters,
} from '../_types';
import { PastOnly, RunSearch, ScopeLists, ScopeSelects, StateFilter, Toolbar } from './run-filters';
import { OpenRuns, Timeline, type Row } from './run-parts';

/** How long typing pauses before the search goes to the server. */
const SEARCH_DEBOUNCE_MS = 300;

function RunsLoading() {
  return (
    <Stack gap="none" role="status" aria-label="Loading runs" aria-busy="true">
      {Array.from({ length: 8 }, (_, i) => (
        <Stack key={i} justify="center" style={{ height: 60 }}>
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
  const roomy = useFitsTable();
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

  // The cards belong to the newest page of every state. Elsewhere the timeline holds all it lists.
  const pastOnly = isPastOnly(filters);
  const cards = filters.quick === 'all' && !pastOnly && feed.pageIndex === 0;
  const [expanded, setExpanded] = useState(false);
  const inProgress = useOpenRuns(filters, feed.runs, counts.stats, cards);
  const queued = useMemo(
    () => [...inProgress, ...feed.runs].filter((r) => r.state === 'pending').map((r) => r.id),
    [inProgress, feed.runs],
  );
  const { queue } = useRunQueue([...new Set(queued)]);
  const { open, rows } = useMemo(() => {
    const byId = indexAgentTypes(agentTypes);
    const known = [...feed.runs, ...inProgress];
    const toRow = (r: RunWithAttribution): Row => ({
      ...toRunRow(r, byId),
      trail: trailOf(handoffsOf(r, known)),
      fresh: feed.liveIds.has(r.id),
      wait: queue.get(r.id),
    });
    const carded = new Set(inProgress.map((r) => r.id));
    return {
      open: inProgress.map(toRow),
      rows: feed.runs.filter((r) => !carded.has(r.id)).map(toRow),
    };
  }, [feed.runs, feed.liveIds, inProgress, agentTypes, queue]);

  const filtered =
    filters.quick !== 'all' ||
    filters.mine ||
    filters.agentTypeId !== null ||
    filters.source !== null ||
    filters.query !== '' ||
    pastOnly;
  const showPager = feed.hasNewer || feed.hasOlder;
  const noRuns = !filtered && !feed.loading && feed.error === null && feed.runs.length === 0;
  const reconnecting = feed.reconnecting && (
    <Callout variant="warning">
      <Text size="caption">Live updates stopped. Reconnecting.</Text>
    </Callout>
  );

  const change = (patch: Partial<RunFilters>) => setFilters((f) => ({ ...f, ...patch }));
  const scope = { filters, onChange: change, agents: agentTypes, agentsError };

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
          {feed.error !== null && feed.runs.length > 0 && (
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
          <OpenRuns
            runs={open}
            query={urlQuery}
            expanded={expanded}
            onExpand={() => setExpanded(true)}
          />
          <Stack direction="horizontal" align="start" gap="loose" minWidth="none">
            <Stack gap="comfortable" grow minWidth="none" align="stretch">
              <Toolbar
                search={<RunSearch value={search} onChange={setSearch} />}
                states={<StateFilter counts={counts} value={filters.quick} onChange={change} />}
              />
              {!roomy && <ScopeSelects {...scope} />}
              {pastOnly && <PastOnly filters={filters} onChange={change} />}
              {feed.freshCount > 0 && (
                <Stack direction="horizontal" justify="center">
                  <Button size="xs" variant="outline" shape="pill" onClick={feed.showFresh}>
                    <Icon name="arrow-up" size="2xs" />
                    {feed.freshCount} new {feed.freshCount === 1 ? 'run' : 'runs'}
                  </Button>
                </Stack>
              )}
              {feed.loading ? (
                <RunsLoading />
              ) : feed.runs.length === 0 && open.length === 0 ? (
                <RunsEmpty
                  error={feed.error}
                  onRetry={feed.retry}
                  onClearFilters={() => {
                    setSearch('');
                    setFilters(DEFAULT_RUN_FILTERS);
                  }}
                />
              ) : (
                <Timeline runs={rows} query={urlQuery} />
              )}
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
            {roomy && <ScopeLists {...scope} />}
          </Stack>
        </>
      )}
    </Stack>
  );
}
