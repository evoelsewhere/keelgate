'use client';

/**
 * @tier 3 — catalogs-scoped. The Catalogs page's Plugins tab: every plugin of the tenant, what it
 * holds and what of it asks for a person. A list where the columns fit, rows below that, or cards.
 */

import { useState } from 'react';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import {
  Button,
  Card,
  CardContent,
  DataTable,
  EmptyState,
  Grid,
  Icon,
  Input,
  NativeSelect,
  SegmentedControl,
  Skeleton,
  Stack,
  Text,
  type DataTableColumn,
} from '@keelgate/hades';
import {
  RecordCard,
  RecordCardList,
  ScrollRow,
  ViewToggle,
  useFitsTable,
  useIsWide,
  type ViewMode,
} from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { PluginSummary } from '@keelgate/shared/api';
import type { Loaded } from '../_hooks/use-loaded';
import { UPLOADS_SLUG } from '../_types';
import { LoadErrorAlert } from './load-error-alert';
import { holdsLine, kindTitle, MAIN_KINDS, pluginStates } from './plugin-words';
import { clampLines } from './skill-chips';
import { StateLine } from './state-line';

const href = (p: PluginSummary) => APP_ROUTES.catalogs.plugin(p.source, p.name);
const key = (p: PluginSummary) => `${p.source}/${p.name}`;
const title = (p: PluginSummary) => p.title || p.name;

/** Where a plugin came from, as a person knows it. */
const sourceLabel = (p: PluginSummary) =>
  p.source === UPLOADS_SLUG ? 'Uploads' : p.sourceName || p.source;

const inBundles = (p: PluginSummary) => p.bundles.map((b) => b.name).join(', ');

function States({ plugin }: { plugin: PluginSummary }) {
  const states = pluginStates(plugin);
  if (states.length === 0) return null;
  return (
    <Stack gap="tight" minWidth="none">
      {states.map((state) => (
        <StateLine key={state.words} status={state.status}>
          {state.words}
        </StateLine>
      ))}
    </Stack>
  );
}

function Source({ plugin }: { plugin: PluginSummary }) {
  const names = inBundles(plugin);
  return (
    <Stack gap="tight" minWidth="none">
      <Text size="caption" color="muted" truncate title={plugin.repository || sourceLabel(plugin)}>
        {sourceLabel(plugin)}
      </Text>
      {names && (
        <Text size="caption" color="subtle" truncate title={names}>
          In {names}
        </Text>
      )}
    </Stack>
  );
}

const columns: DataTableColumn<PluginSummary>[] = [
  {
    id: 'plugin',
    header: 'Plugin',
    gridWidth: 'minmax(0, 1.5fr)',
    minWidth: '14rem',
    wrap: true,
    cell: (p) => (
      <Stack gap="tight" minWidth="none">
        <Text size="supporting" weight="emphasis" style={{ overflowWrap: 'anywhere' }}>
          {title(p)}
        </Text>
        {p.description && (
          <Text size="caption" color="muted" title={p.description} style={clampLines(2)}>
            {p.description}
          </Text>
        )}
      </Stack>
    ),
  },
  {
    id: 'holds',
    header: 'Holds',
    gridWidth: 'minmax(0, 1fr)',
    minWidth: '10rem',
    wrap: true,
    cell: (p) => (
      <Text size="caption" color="muted">
        {holdsLine(p.counts) || 'Nothing read yet'}
      </Text>
    ),
  },
  {
    id: 'state',
    header: 'State',
    gridWidth: '14rem',
    minWidth: '11rem',
    wrap: true,
    cell: (p) => <States plugin={p} />,
  },
  {
    id: 'source',
    header: 'Source',
    gridWidth: '12rem',
    minWidth: '8rem',
    cell: (p) => <Source plugin={p} />,
  },
];

function PluginCards({ plugins }: { plugins: PluginSummary[] }) {
  const router = useRouter();
  return (
    <Grid cols={{ base: 1, md: 2, xl: 3 }} gap="cozy">
      {plugins.map((p) => (
        <Card key={key(p)} column interactive onClick={() => router.push(href(p))}>
          <CardContent padded compact grow>
            <Stack gap="snug" grow minWidth="none">
              {/* The name is the link a keyboard and a new tab use; a press elsewhere does the same. */}
              <Text asChild size="supporting" weight="strong" style={{ overflowWrap: 'anywhere' }}>
                <Link href={href(p)} onClick={(event) => event.stopPropagation()}>
                  {title(p)}
                </Link>
              </Text>
              <Text size="supporting" color="muted" style={clampLines(3)} title={p.description}>
                {p.description}
              </Text>
              <Stack grow />
              <Text size="caption">{holdsLine(p.counts)}</Text>
              <States plugin={p} />
              <Source plugin={p} />
            </Stack>
          </CardContent>
        </Card>
      ))}
    </Grid>
  );
}

function PluginRows({ plugins }: { plugins: PluginSummary[] }) {
  const router = useRouter();
  const wide = useFitsTable();
  if (wide) {
    return (
      <DataTable
        data={plugins}
        columns={columns}
        getRowKey={key}
        noun="plugins"
        onRowClick={(p) => router.push(href(p))}
        rowLabel={(p) => `Open ${title(p)}`}
        columnToggle={false}
      />
    );
  }
  return (
    <RecordCardList>
      {plugins.map((p) => (
        <RecordCard
          key={key(p)}
          title={title(p)}
          label={`Open ${title(p)}`}
          onClick={() => router.push(href(p))}
          subtitle={
            <Stack gap="tight" minWidth="none">
              <Text size="caption">{holdsLine(p.counts) || 'Nothing read yet'}</Text>
              <States plugin={p} />
              <Text size="caption" color="subtle" truncate>
                {sourceLabel(p)}
                {p.bundles.length > 0 && `, in ${inBundles(p)}`}
              </Text>
            </Stack>
          }
        />
      ))}
    </RecordCardList>
  );
}

const matches = (p: PluginSummary, query: string) =>
  [title(p), p.name, p.description, sourceLabel(p)].some((v) => v.toLowerCase().includes(query));

/** `add` is the button the empty state offers, left out for a caller who cannot add. */
export function PluginsTab({
  plugins,
  add,
}: {
  plugins: Loaded<PluginSummary[]>;
  add?: React.ReactNode;
}) {
  const isDesktop = useIsWide();
  const [preferredView, setView] = useState<ViewMode>('list');
  const view: ViewMode = isDesktop ? preferredView : 'list';
  const [search, setSearch] = useState('');
  const [source, setSource] = useState('');
  const [holds, setHolds] = useState('');
  const { data, error, reload } = plugins;

  if (error) {
    return <LoadErrorAlert title="The plugins did not load" error={error} onRetry={reload} />;
  }
  if (!data) return <ListSkeleton label="Loading plugins" />;
  if (data.length === 0) {
    return (
      <EmptyState
        icon="box"
        title="No plugins yet"
        description="A plugin brings skills, commands, subagents, rules, hooks and servers together. Import one from a repository or upload it."
        action={add}
      />
    );
  }

  const sources = [...new Map(data.map((p) => [p.source, sourceLabel(p)]))].map(
    ([value, label]) => ({
      value,
      label,
      count: data.filter((p) => p.source === value).length,
    }),
  );
  const kinds = MAIN_KINDS.filter((kind) => data.some((p) => p.counts[kind]));
  const query = search.trim().toLowerCase();
  const shown = data.filter(
    (p) =>
      (!source || p.source === source) &&
      (!holds || !!p.counts[holds as (typeof kinds)[number]]) &&
      (!query || matches(p, query)),
  );
  const clear = () => {
    setSearch('');
    setSource('');
    setHolds('');
  };

  return (
    <Stack gap="comfortable">
      <Stack
        direction={{ base: 'vertical', md: 'horizontal' }}
        {...(isDesktop && { align: 'center' as const })}
        justify="between"
        gap="snug"
      >
        <Stack
          direction={{ base: 'vertical', md: 'horizontal' }}
          {...(isDesktop && { align: 'center' as const })}
          gap="snug"
          minWidth="none"
        >
          <Stack style={isDesktop ? { width: '16rem', flexShrink: 0 } : undefined}>
            <Input
              placeholder="Search plugins…"
              aria-label="Search plugins"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              startAdornment={<Icon name="search" size="2xs" label="" />}
            />
          </Stack>
          {sources.length > 1 && (
            <ScrollRow>
              <SegmentedControl
                aria-label="Filter by source"
                value={source || 'all'}
                onChange={(v) => setSource(v === 'all' ? '' : v)}
                options={[{ value: 'all', label: 'All', count: data.length }, ...sources]}
              />
            </ScrollRow>
          )}
        </Stack>
        <Stack direction="horizontal" align="center" gap="snug" shrink={false}>
          <NativeSelect
            aria-label="Filter by what a plugin holds"
            value={holds}
            onChange={(e) => setHolds(e.target.value)}
          >
            <option value="">Holds anything</option>
            {kinds.map((kind) => (
              <option key={kind} value={kind}>
                Holds {kindTitle(kind).toLowerCase()}
              </option>
            ))}
          </NativeSelect>
          {isDesktop && <ViewToggle viewMode={view} onToggle={setView} />}
        </Stack>
      </Stack>

      {shown.length === 0 ? (
        <EmptyState
          icon="search"
          title="No plugins match"
          description="Try a broader search, or clear the filters."
          action={
            <Button variant="outline" size="sm" onClick={clear}>
              Clear filters
            </Button>
          }
        />
      ) : view === 'cards' ? (
        <PluginCards plugins={shown} />
      ) : (
        <PluginRows plugins={shown} />
      )}
    </Stack>
  );
}

/** One card of rows at their final height, while a list loads. */
export function ListSkeleton({ label }: { label: string }) {
  return (
    <Card column role="status" aria-label={label}>
      <CardContent padded>
        <Stack gap="comfortable">
          {Array.from({ length: 5 }, (_, i) => (
            <Stack key={i} gap="snug">
              <Skeleton shape="line" width="quarter" size="sm" />
              <Skeleton shape="line" width="half" size="sm" />
            </Stack>
          ))}
        </Stack>
      </CardContent>
    </Card>
  );
}
