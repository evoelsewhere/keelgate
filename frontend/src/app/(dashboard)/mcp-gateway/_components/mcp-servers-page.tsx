'use client';

/** @tier 3 — mcp-gateway-scoped, used by integrations-tabs. The Integrations page's MCP servers tab: cards or table, multi-select, config builder. */

import { useCallback, useMemo, useState } from 'react';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import {
  Alert,
  Badge,
  Button,
  Card,
  CardContent,
  CardFooter,
  CardHeader,
  Checkbox,
  EmptyState,
  Grid,
  Icon,
  Input,
  SaveBar,
  SegmentedControl,
  Stack,
  StatusDot,
  Text,
} from '@keelgate/hades';
import type { IconName } from '@keelgate/hades';
import {
  ClampedList,
  FilterChip,
  IntegrationMark,
  SmartTable,
  ViewToggle,
  useIsDesktop,
} from '@keelgate/components';
import type { DataTableColumn, IntegrationSummary, ViewMode } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { PLATFORM_MCP_SERVER } from '@keelgate/lib/mcp';
import type { McpServer } from '../_types';
import { relativeTime } from '@keelgate/lib/relative-time';
import { serverRollupScope } from '../_types';
import { ServerAvatar } from './server-avatar';
import { BuildConfigWizard } from './build-config-wizard';

type Filter = 'all' | 'global' | 'tenant';

interface McpServersPageProps {
  servers: McpServer[];
  error: string | null;
  /** The tenant's integrations, read once by the page that holds this list. */
  integrations?: ReadonlyMap<string, IntegrationSummary>;
}

const NO_INTEGRATIONS: ReadonlyMap<string, IntegrationSummary> = new Map();

const FILTER_LABELS: Record<Filter, string> = { all: 'All', global: 'Global', tenant: 'Tenant' };

function matchesQuery(s: McpServer, q: string): boolean {
  return (
    s.display_name.toLowerCase().includes(q) ||
    s.name.toLowerCase().includes(q) ||
    (s.integration ?? '').toLowerCase().includes(q) ||
    (s.description ?? '').toLowerCase().includes(q)
  );
}

/** What the marks on its servers show of each owning integration. */
type OwnerOf = (integration: string) => IntegrationSummary | undefined;

/** A small link to the Integration that owns a server, if one does. */
function OwnerMark({ server, ownerOf }: { server: McpServer; ownerOf: OwnerOf }) {
  if (!server.integration) return null;
  const owner = ownerOf(server.integration);
  return (
    <IntegrationMark
      integration={server.integration}
      provider={owner?.provider}
      displayName={owner?.displayName}
    />
  );
}

const HEALTH_DOT = { healthy: 'healthy', stale: 'degraded' } as const;
const HEALTH_LABEL: Record<string, string> = { healthy: 'Healthy', stale: 'Stale' };

function healthDot(status: string): 'healthy' | 'degraded' | 'idle' {
  return status === 'healthy' || status === 'stale' ? HEALTH_DOT[status] : 'idle';
}

function HealthDot({ status }: { status: string }) {
  return (
    <StatusDot status={healthDot(status)} size="sm" role="img" aria-label={`Status: ${status}`} />
  );
}

/**
 * How many servers are in each health state. It leads the page: a stale or unreachable server is
 * what the reader came to find, so the figure sits above every filter and the count of tools
 * those servers offer is beside it.
 */
function HealthSummary({ servers }: { servers: McpServer[] }) {
  const tools = servers.reduce((sum, s) => sum + s.tool_count, 0);
  const healthy = servers.filter((s) => s.status === 'healthy').length;
  const stale = servers.filter((s) => s.status === 'stale').length;
  const unknown = servers.length - healthy - stale;
  const attention = [
    { status: 'degraded', label: 'stale', count: stale },
    { status: 'idle', label: 'unknown', count: unknown },
  ] as const;
  return (
    <Stack
      direction="horizontal"
      align="center"
      gap="comfortable"
      wrap
      data-slot="mcp-health-summary"
    >
      <Text size="supporting" color="muted" tabular>
        {servers.length} server{servers.length === 1 ? '' : 's'}, {tools.toLocaleString()} tools
      </Text>
      <Stack direction="horizontal" align="center" gap="tight">
        <StatusDot status="healthy" size="sm" />
        <Text size="caption" color="muted" tabular>
          {healthy} healthy
        </Text>
      </Stack>
      {attention.map(({ status, label, count }) =>
        count > 0 ? (
          <Stack key={label} direction="horizontal" align="center" gap="tight">
            <StatusDot status={status} size="sm" />
            <Text size="caption" weight="emphasis" tabular>
              {count} {label}
            </Text>
          </Stack>
        ) : null,
      )}
    </Stack>
  );
}

function MetaBadge({ icon, children }: { icon: IconName; children: React.ReactNode }) {
  return (
    <Badge variant="secondary" size="sm">
      <Icon name={icon} size="2xs" />
      {children}
    </Badge>
  );
}

function ScopeBadge({ global }: { global: boolean }) {
  return <MetaBadge icon={global ? 'globe' : 'building'}>{global ? 'Global' : 'Tenant'}</MetaBadge>;
}

function IdentityBadge({ delegated }: { delegated: boolean }) {
  return (
    <MetaBadge icon={delegated ? 'user' : 'box'}>{delegated ? 'Delegated' : 'Service'}</MetaBadge>
  );
}

function CapabilityList({ domains, maxRows }: { domains: string[]; maxRows?: number }) {
  return (
    <ClampedList
      items={domains}
      getKey={(d) => d}
      noun="capabilities"
      {...(maxRows === undefined ? { max: 3 } : { maxRows })}
      renderItem={(d) => (
        <Badge variant="elevated" size="sm" mono>
          {d}
        </Badge>
      )}
    />
  );
}

export function McpServersPage({
  servers,
  error,
  integrations = NO_INTEGRATIONS,
}: McpServersPageProps) {
  const router = useRouter();
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [preferredView, setViewMode] = useState<ViewMode>('cards');
  // The table needs room, so phones always get cards and no toggle.
  const isDesktop = useIsDesktop();
  const viewMode: ViewMode = isDesktop ? preferredView : 'cards';
  const [filter, setFilter] = useState<Filter>('all');
  const [query, setQuery] = useState('');
  const [panelOpen, setPanelOpen] = useState(false);
  const ownerOf = useCallback<OwnerOf>((name) => integrations.get(name), [integrations]);

  // The scope filter and the text query apply to both layouts. The table filters by the
  // query itself, so it is passed down as controlled search.
  const scoped = useMemo(
    () =>
      servers.filter((s) =>
        filter === 'global' ? s.global : filter === 'tenant' ? !s.global : true,
      ),
    [servers, filter],
  );
  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return q ? scoped.filter((s) => matchesQuery(s, q)) : scoped;
  }, [scoped, query]);

  const open = useCallback(
    (name: string) => router.push(APP_ROUTES.mcpGateway.server(name)),
    [router],
  );
  const toggle = useCallback(
    (name: string) =>
      setSelected((prev) => {
        const next = new Set(prev);
        if (next.has(name)) next.delete(name);
        else next.add(name);
        return next;
      }),
    [],
  );
  const selectedList = servers.filter((s) => selected.has(s.name));

  const filterCounts: Record<Filter, number> = {
    all: servers.length,
    global: servers.filter((s) => s.global).length,
    tenant: servers.filter((s) => !s.global).length,
  };
  const filters = Object.keys(FILTER_LABELS) as Filter[];

  return (
    <Stack gap="comfortable">
      {error ? (
        <Alert variant="error">
          <Icon name="triangle-alert" color="status-error" />
          <Text size="caption" color="status-error">
            {error}
          </Text>
        </Alert>
      ) : servers.length === 0 ? (
        <EmptyState
          icon="server"
          title="No MCP servers"
          description="MCP servers are declared as MCPServer resources and read by the tool gateway. This tenant has none yet."
        />
      ) : (
        <>
          <HealthSummary servers={servers} />
          {viewMode === 'cards' ? (
            <>
              <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
                <Stack asChild grow maxWidth={{ base: 'full', md: 'card' }}>
                  <Input
                    type="search"
                    placeholder="Search servers…"
                    aria-label="Search servers"
                    value={query}
                    onChange={(e) => setQuery(e.target.value)}
                  />
                </Stack>
                {isDesktop ? <ViewToggle viewMode={viewMode} onToggle={setViewMode} /> : null}
              </Stack>

              <Stack direction="horizontal" align="center" gap="snug" wrap>
                {filters.map((f) => (
                  <FilterChip
                    key={f}
                    label={FILTER_LABELS[f]}
                    count={filterCounts[f]}
                    active={filter === f}
                    onClick={() => setFilter(f)}
                  />
                ))}
              </Stack>

              {filtered.length === 0 ? (
                <EmptyState
                  icon="search"
                  title="No matches"
                  description="No servers match your search or filter. Try a different query."
                />
              ) : (
                <Grid cols={{ base: 1, lg: 2 }} gap="comfortable">
                  {filtered.map((s) => (
                    <ServerCard
                      key={s.name}
                      server={s}
                      ownerOf={ownerOf}
                      selected={selected.has(s.name)}
                      onToggle={() => toggle(s.name)}
                    />
                  ))}
                </Grid>
              )}
            </>
          ) : (
            <ServerTable
              servers={scoped}
              ownerOf={ownerOf}
              filtered={filter !== 'all'}
              selected={selected}
              onToggle={toggle}
              onOpen={open}
              query={query}
              onQueryChange={setQuery}
              quickFilters={
                <SegmentedControl
                  aria-label="Filter by access"
                  value={filter}
                  onChange={(v) => setFilter(v as Filter)}
                  options={filters.map((f) => ({
                    value: f,
                    label: FILTER_LABELS[f],
                    count: filterCounts[f],
                  }))}
                />
              }
              toolbarActions={<ViewToggle viewMode={viewMode} onToggle={setViewMode} />}
            />
          )}
        </>
      )}

      {/* Room for the floating bar below the last card or row. */}
      {selected.size > 0 ? <Stack aria-hidden paddingBottom="spacious" /> : null}

      {/* Floating selection bar: the build-config step is in it once a server is selected. */}
      <SaveBar
        visible={selected.size > 0}
        dirtyLabel={`${selected.size} selected`}
        saveLabel="Build config"
        discardLabel="Clear"
        onSave={() => setPanelOpen(true)}
        onDiscard={() => setSelected(new Set())}
      />

      {panelOpen && selectedList.length > 0 ? (
        <BuildConfigWizard
          servers={servers}
          selected={[...selected]}
          onClose={() => setPanelOpen(false)}
        />
      ) : null}
    </Stack>
  );
}

// ── Card view ────────────────────────────────────────────────────────────────

function ServerCard({
  server,
  ownerOf,
  selected,
  onToggle,
}: {
  server: McpServer;
  ownerOf: OwnerOf;
  selected: boolean;
  onToggle: () => void;
}) {
  const synced = relativeTime(server.last_synced);
  const healthy = server.status === 'healthy';
  return (
    <Card column interactive selected={selected} selectedVariant="outline" onClick={onToggle}>
      <CardHeader compact>
        <Stack direction="horizontal" align="center" gap="cozy" minWidth="none">
          <ServerAvatar name={server.display_name} accent={server.name === PLATFORM_MCP_SERVER} />
          <Stack grow gap="none" minWidth="none">
            <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
              <Text weight="strong" truncate title={server.display_name}>
                {server.display_name}
              </Text>
              <HealthDot status={server.status} />
            </Stack>
            <Text mono size="caption" color="muted" truncate title={serverRollupScope(server.name)}>
              {serverRollupScope(server.name)}
            </Text>
          </Stack>
          <Stack onClick={(e) => e.stopPropagation()} padding="snug">
            <Checkbox
              size="lg"
              checked={selected}
              onChange={onToggle}
              aria-label={`Select ${server.display_name}`}
            />
          </Stack>
        </Stack>
      </CardHeader>

      <CardContent grow>
        <Stack gap="cozy">
          <Text size="supporting" color="muted">
            {server.description || 'No description provided.'}
          </Text>
          <Stack direction="horizontal" wrap align="center" gap="tight">
            <ScopeBadge global={server.global} />
            <IdentityBadge delegated={server.caller_identity === 'forward'} />
            <CapabilityList domains={server.domains} />
          </Stack>
          <OwnerMark server={server} ownerOf={ownerOf} />
        </Stack>
      </CardContent>

      <CardFooter compact justify="between">
        <Stack direction="horizontal" align="center" gap="cozy" wrap minWidth="none">
          <Text size="caption" color="muted">
            <Text as="span" size="caption" weight="strong">
              {server.tool_count}
            </Text>{' '}
            tools
          </Text>
          {healthy ? null : (
            <Stack direction="horizontal" align="center" gap="tight">
              <StatusDot status={healthDot(server.status)} size="sm" />
              <Text size="caption" weight="emphasis">
                {HEALTH_LABEL[server.status] ?? 'Unknown'}
              </Text>
            </Stack>
          )}
          <Text size="caption" color="muted">
            {synced === 'never' ? 'Never synced' : `Synced ${synced}`}
          </Text>
        </Stack>
        <Button
          asChild
          variant="ghost"
          size="sm"
          responsiveSize="lg"
          onClick={(e) => e.stopPropagation()}
        >
          <Link href={APP_ROUTES.mcpGateway.server(server.name)}>
            Details
            <Icon name="chevron-right" size="2xs" />
          </Link>
        </Button>
      </CardFooter>
    </Card>
  );
}

// ── Table view ───────────────────────────────────────────────────────────────

function ServerTable({
  filtered,
  servers,
  ownerOf,
  selected,
  onToggle,
  onOpen,
  query,
  onQueryChange,
  quickFilters,
  toolbarActions,
}: {
  servers: McpServer[];
  ownerOf: OwnerOf;
  /** True when the access filter, not the data, may be why the table is empty. */
  filtered: boolean;
  selected: Set<string>;
  onToggle: (name: string) => void;
  onOpen: (name: string) => void;
  query: string;
  onQueryChange: (query: string) => void;
  quickFilters: React.ReactNode;
  toolbarActions: React.ReactNode;
}) {
  const columns = useMemo<DataTableColumn<McpServer>[]>(
    () => [
      {
        id: 'select',
        header: '',
        gridWidth: '2.5rem',
        locked: true,
        cell: (s) => (
          <Stack onClick={(e) => e.stopPropagation()}>
            <Checkbox
              size="md"
              checked={selected.has(s.name)}
              onChange={() => onToggle(s.name)}
              aria-label={`Select ${s.display_name}`}
            />
          </Stack>
        ),
      },
      {
        id: 'server',
        header: 'Server',
        gridWidth: 'minmax(0, 2fr)',
        minWidth: '14rem',
        sortable: true,
        sortAccessor: (s) => s.display_name.toLowerCase(),
        cell: (s) => (
          <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
            <ServerAvatar name={s.display_name} accent={s.name === PLATFORM_MCP_SERVER} size="sm" />
            <Stack gap="none" minWidth="none">
              <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
                <Text weight="strong" size="supporting" truncate title={s.display_name}>
                  {s.display_name}
                </Text>
                <HealthDot status={s.status} />
                <OwnerMark server={s} ownerOf={ownerOf} />
              </Stack>
              <Text mono size="caption" color="muted" truncate>
                {serverRollupScope(s.name)}
              </Text>
            </Stack>
          </Stack>
        ),
      },
      {
        id: 'access',
        header: 'Access',
        gridWidth: '7rem',
        minWidth: '6rem',
        sortable: true,
        sortAccessor: (s) => (s.global ? 'global' : 'tenant'),
        cell: (s) => <ScopeBadge global={s.global} />,
      },
      {
        id: 'identity',
        header: 'Identity',
        gridWidth: '8rem',
        minWidth: '7rem',
        cell: (s) => <IdentityBadge delegated={s.caller_identity === 'forward'} />,
      },
      {
        id: 'capabilities',
        header: 'Capabilities',
        gridWidth: 'minmax(0, 3fr)',
        minWidth: '14rem',
        wrap: true,
        cell: (s) => <CapabilityList domains={s.domains} maxRows={2} />,
      },
      {
        id: 'tools',
        header: 'Tools',
        gridWidth: '5rem',
        minWidth: '4rem',
        align: 'right',
        sortable: true,
        sortAccessor: (s) => s.tool_count,
        cell: (s) => (
          <Text weight="emphasis" size="supporting" tabular>
            {s.tool_count}
          </Text>
        ),
      },
      {
        id: 'actions',
        header: '',
        pinEnd: true,
        locked: true,
        gridWidth: '3rem',
        cell: (s) => (
          <Button
            variant="ghost"
            size="icon-sm"
            responsiveSize="icon"
            aria-label={`Open ${s.display_name}`}
            onClick={(e) => {
              e.stopPropagation();
              onOpen(s.name);
            }}
          >
            <Icon name="chevron-right" size="2xs" />
          </Button>
        ),
      },
    ],
    [selected, onToggle, onOpen, ownerOf],
  );

  return (
    <SmartTable
      tableId="mcpServers"
      data={servers}
      columns={columns}
      getRowKey={(s) => s.name}
      noun="servers"
      searchPlaceholder="Search servers…"
      searchFn={matchesQuery}
      searchQuery={query}
      onSearchChange={onQueryChange}
      defaultSortId="server"
      defaultSortDir="asc"
      onRowClick={(s) => onOpen(s.name)}
      rowLabel={(s) => `Open ${s.display_name}`}
      emptyMessage={filtered ? 'No servers match this access filter.' : 'No MCP servers.'}
      filteredEmptyMessage="No servers match your search."
      quickFilters={quickFilters}
      toolbarActions={toolbarActions}
    />
  );
}
