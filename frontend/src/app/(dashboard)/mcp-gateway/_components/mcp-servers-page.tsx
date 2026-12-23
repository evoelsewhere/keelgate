'use client';

/**
 * @tier 3 — mcp-gateway-scoped, used by integrations-tabs. The Integrations page's MCP servers
 * tab: the servers as rows or cards, and the mode that builds one client config for several.
 */

import { useCallback, useState } from 'react';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import {
  Anchor,
  Button,
  Card,
  CardContent,
  Checkbox,
  EmptyState,
  Grid,
  Input,
  SegmentedControl,
  Stack,
  Text,
  Icon,
} from '@keelgate/hades';
import {
  IntegrationMark,
  ItemStateWords,
  RecordCard,
  RecordList,
  ScrollRow,
  SmartTable,
  useFitsTable,
  useNow,
  useRefreshWhileConnecting,
  ViewToggle,
} from '@keelgate/components';
import type { DataTableColumn, IntegrationSummary, ViewMode } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { McpServerRow } from '../_types';
import { useHasScope, useTenantLocked } from '../../_components/permissions-provider';
import { ServerFormDialog } from './server-form-dialog';
import { BuildConfigWizard } from './build-config-wizard';
import { HealthWords } from './health-words';
import { actsAs, healthOf, needsAttention, toolCount, type Health } from './server-words';

type Filter = 'all' | 'global' | 'tenant' | 'attention';

const FILTERS: { value: Filter; label: string; keeps: (s: McpServerRow) => boolean }[] = [
  { value: 'all', label: 'All', keeps: () => true },
  { value: 'global', label: 'Global', keeps: (s) => s.global },
  { value: 'tenant', label: 'Tenant', keeps: (s) => !s.global },
  { value: 'attention', label: 'Needs attention', keeps: needsAttention },
];

interface McpServersPageProps {
  servers: McpServerRow[];
  error: string | null;
  /** False when the tenant takes its changes from files. */
  apiAuthoring?: boolean;
  /** The tenant's integrations, read once by the page that holds this list. */
  integrations?: ReadonlyMap<string, IntegrationSummary>;
}

const NO_INTEGRATIONS: ReadonlyMap<string, IntegrationSummary> = new Map();

function matchesQuery(s: McpServerRow, q: string): boolean {
  return [s.display_name, s.name, s.integration, s.description].some((v) =>
    v?.toLowerCase().includes(q),
  );
}

/** Two lines of a description; the rest is on the server's page. */
const TWO_LINES = {
  display: '-webkit-box',
  WebkitLineClamp: 2,
  WebkitBoxOrient: 'vertical',
  overflow: 'hidden',
} as const;

/** "Still connecting" or "Managed in files", for a server this person may manage or look into. */
function StateWords({ server }: { server: McpServerRow }) {
  // A part of an integration and a platform-wide server say what they are elsewhere.
  if (server.integration || server.global) return null;
  return <ItemStateWords item={server.item} />;
}

/** The mark of the Integration that owns a server, a link of its own inside a pressable row. */
function OwnerMark({
  server,
  integrations,
}: {
  server: McpServerRow;
  integrations: ReadonlyMap<string, IntegrationSummary>;
}) {
  if (!server.integration) return null;
  const owner = integrations.get(server.integration);
  return (
    <Stack direction="horizontal" onClick={(e) => e.stopPropagation()} minWidth="none">
      <IntegrationMark
        integration={server.integration}
        provider={owner?.provider}
        displayName={owner?.displayName}
      />
    </Stack>
  );
}

interface Choice {
  /** Whether servers are being chosen for a config. */
  building: boolean;
  chosen: ReadonlySet<string>;
  toggle: (name: string) => void;
}

function Choose({ server, choice }: { server: McpServerRow; choice: Choice }) {
  return (
    <Stack onClick={(e) => e.stopPropagation()}>
      <Checkbox
        checked={choice.chosen.has(server.name)}
        onChange={() => choice.toggle(server.name)}
        aria-label={`Choose ${server.display_name}`}
      />
    </Stack>
  );
}

export function McpServersPage({
  servers,
  error,
  apiAuthoring = true,
  integrations = NO_INTEGRATIONS,
}: McpServersPageProps) {
  const holdsWrite = useHasScope('platform:mcp-servers:write');
  const locked = useTenantLocked();
  const canAdd = holdsWrite && apiAuthoring && !locked;
  const [adding, setAdding] = useState(false);
  useRefreshWhileConnecting(servers.some((s) => s.item?.state === 'connecting'));
  const router = useRouter();
  const fitsTable = useFitsTable();
  const now = useNow();
  const [view, setView] = useState<ViewMode>('list');
  const [filter, setFilter] = useState<Filter>('all');
  const [query, setQuery] = useState('');
  const [building, setBuilding] = useState(false);
  const [chosen, setChosen] = useState<ReadonlySet<string>>(new Set());
  const [showing, setShowing] = useState(false);

  const toggle = useCallback(
    (name: string) =>
      setChosen((before) => {
        const next = new Set(before);
        if (!next.delete(name)) next.add(name);
        return next;
      }),
    [],
  );
  const choice: Choice = { building, chosen, toggle };
  const stopBuilding = () => {
    setBuilding(false);
    setChosen(new Set());
  };
  /** A press on a server opens it, or chooses it while a config is being built. */
  const press = (name: string) =>
    building ? toggle(name) : router.push(APP_ROUTES.mcpGateway.server(name));

  const counted = FILTERS.map((f) => ({ ...f, count: servers.filter(f.keeps).length }))
    // "Needs attention" is offered only when something does.
    .filter((f) => f.value !== 'attention' || f.count > 0);
  const active = counted.find((f) => f.value === filter) ?? counted[0]!;
  const scoped = servers.filter(active.keeps);
  // The cards search here; the table and the rows search the same text themselves.
  const needle = query.trim().toLowerCase();
  const found = needle ? scoped.filter((s) => matchesQuery(s, needle)) : scoped;

  if (error) {
    return (
      <Stack role="alert">
        <EmptyState
          icon="triangle-alert"
          title="MCP servers did not load"
          description={error}
          action={
            <Button variant="outline" onClick={() => router.refresh()}>
              Try again
            </Button>
          }
        />
      </Stack>
    );
  }
  const addButton = canAdd && (
    <Button variant="outline" onClick={() => setAdding(true)}>
      <Icon name="plus" size="2xs" />
      Add server
    </Button>
  );
  const addDialog = adding && (
    <ServerFormDialog
      onClose={() => setAdding(false)}
      onSaved={(name) => {
        setAdding(false);
        router.push(APP_ROUTES.mcpGateway.server(name));
      }}
    />
  );

  if (servers.length === 0) {
    return (
      <>
        <EmptyState
          icon="server"
          title="No MCP servers yet"
          description={
            canAdd
              ? 'Add one here, or declare it in the configuration.'
              : 'An admin declares MCP servers in the configuration.'
          }
          {...(addButton && { action: addButton })}
        />
        {addDialog}
      </>
    );
  }

  const filters = (
    <SegmentedControl
      aria-label="Filter servers"
      value={active.value}
      onChange={(v) => setFilter(v as Filter)}
      options={counted.map(({ value, label, count }) => ({ value, label, count }))}
    />
  );
  const buildButton = (
    <Button
      variant="outline"
      aria-pressed={building}
      onClick={() => (building ? stopBuilding() : setBuilding(true))}
    >
      <Icon name="terminal" size="2xs" />
      Build client config
    </Button>
  );
  const viewToggle = <ViewToggle viewMode={view} onToggle={setView} />;
  const health = (s: McpServerRow): Health => healthOf(s, now);
  const clear = () => setFilter('all');

  const columns: DataTableColumn<McpServerRow>[] = [
    ...(building
      ? [
          {
            id: 'choose',
            header: '',
            gridWidth: '2.5rem',
            locked: true,
            cell: (s: McpServerRow) => <Choose server={s} choice={choice} />,
          },
        ]
      : []),
    {
      id: 'server',
      header: 'Server',
      gridWidth: 'minmax(0, 1fr)',
      minWidth: '18rem',
      locked: true,
      sortable: true,
      sortAccessor: (s) => s.display_name.toLowerCase(),
      cell: (s) => (
        <Stack gap="none" minWidth="none">
          <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
            <Text size="supporting" weight="emphasis" truncate title={s.display_name}>
              {s.display_name}
            </Text>
            <OwnerMark server={s} integrations={integrations} />
            <StateWords server={s} />
          </Stack>
          <Text size="caption" color="muted" truncate title={s.description}>
            {s.description || 'No description'}
          </Text>
        </Stack>
      ),
    },
    {
      id: 'health',
      header: 'Health',
      gridWidth: '10rem',
      minWidth: '10rem',
      sortable: true,
      sortAccessor: (s) => health(s).label,
      cell: (s) => (
        <Stack gap="none" minWidth="none">
          <HealthWords health={health(s)} />
          <Text size="caption" color="subtle" truncate>
            {health(s).detail}
          </Text>
        </Stack>
      ),
    },
    {
      id: 'actsAs',
      header: 'Acts as',
      gridWidth: '7rem',
      minWidth: '6rem',
      sortable: true,
      sortAccessor: actsAs,
      cell: (s) => <Text size="supporting">{actsAs(s)}</Text>,
    },
    {
      id: 'tools',
      header: 'Tools',
      gridWidth: '6rem',
      minWidth: '5rem',
      align: 'right',
      sortable: true,
      sortAccessor: (s) => s.tool_count,
      cell: (s) => (
        <Text size="supporting" tabular align="end">
          {s.tool_count.toLocaleString('en-US')}
        </Text>
      ),
    },
  ];

  const asCards = fitsTable && view === 'cards';

  return (
    <Stack gap="comfortable">
      {asCards ? (
        <Stack gap="cozy">
          <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
            <Stack direction="horizontal" align="center" gap="snug" wrap grow>
              <Stack style={{ width: '18rem' }}>
                <Input
                  type="search"
                  placeholder="Search servers…"
                  aria-label="Search servers"
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                />
              </Stack>
              {filters}
            </Stack>
            <Stack direction="horizontal" align="center" gap="snug">
              {addButton}
              {buildButton}
              {viewToggle}
            </Stack>
          </Stack>
          {found.length === 0 ? (
            <EmptyState
              icon="search-x"
              title="No servers match"
              description="Try a different search or filter."
            />
          ) : (
            <Grid cols={{ base: 1, lg: 3 }} gap="comfortable">
              {found.map((s) => (
                <Card
                  key={s.name}
                  column
                  interactive
                  selected={chosen.has(s.name)}
                  selectedVariant="outline"
                  onClick={() => press(s.name)}
                >
                  <CardContent padded grow>
                    <Stack gap="snug" grow>
                      <Stack direction="horizontal" align="center" justify="between" gap="snug">
                        {building && <Choose server={s} choice={choice} />}
                        <Stack grow minWidth="none">
                          <Anchor asChild>
                            <Link
                              href={APP_ROUTES.mcpGateway.server(s.name)}
                              onClick={(e) => e.stopPropagation()}
                            >
                              {s.display_name}
                            </Link>
                          </Anchor>
                        </Stack>
                        <HealthWords health={health(s)} />
                      </Stack>
                      <Text size="supporting" color="muted" style={TWO_LINES}>
                        {s.description || 'No description'}
                      </Text>
                      <Stack direction="horizontal" align="center" gap="snug" wrap>
                        <Text size="caption" color="muted">
                          {toolCount(s.tool_count)}, acts as {actsAs(s).toLowerCase()}
                        </Text>
                        <OwnerMark server={s} integrations={integrations} />
                        <StateWords server={s} />
                      </Stack>
                    </Stack>
                  </CardContent>
                </Card>
              ))}
            </Grid>
          )}
        </Stack>
      ) : fitsTable ? (
        <SmartTable
          tableId="mcpServers"
          data={scoped}
          columns={columns}
          getRowKey={(s) => s.name}
          noun="servers"
          columnToggle={false}
          searchPlaceholder="Search servers…"
          searchFn={matchesQuery}
          searchQuery={query}
          onSearchChange={setQuery}
          defaultSortId="server"
          defaultSortDir="asc"
          onRowClick={(s) => press(s.name)}
          rowLabel={(s) => `${building ? 'Choose' : 'Open'} ${s.display_name}`}
          filtered={active.value !== 'all'}
          onClearFilters={clear}
          filteredEmptyMessage="No servers match"
          quickFilters={filters}
          toolbarActions={
            <Stack direction="horizontal" align="center" gap="snug">
              {addButton}
              {buildButton}
              {viewToggle}
            </Stack>
          }
        />
      ) : (
        <RecordList
          data={scoped}
          getRowKey={(s) => s.name}
          sortBy={(s) => s.display_name}
          noun="servers"
          searchPlaceholder="Search servers…"
          searchFn={matchesQuery}
          filtered={active.value !== 'all'}
          onClearFilters={clear}
          filteredEmptyMessage="No servers match"
          toolbar={
            <Stack gap="snug" minWidth="none">
              <ScrollRow>{filters}</ScrollRow>
              <Stack direction="horizontal" gap="snug" wrap>
                {addButton}
                {buildButton}
              </Stack>
            </Stack>
          }
          renderItem={(s) => (
            <RecordCard
              title={s.display_name}
              {...(building && { leading: <Choose server={s} choice={choice} /> })}
              subtitle={
                <Text size="caption" color="muted" style={TWO_LINES}>
                  {s.description || 'No description'}
                </Text>
              }
              trailing={<HealthWords health={health(s)} />}
              footer={
                <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
                  <Text size="caption" color="muted">
                    {toolCount(s.tool_count)}, acts as {actsAs(s).toLowerCase()}
                  </Text>
                  <OwnerMark server={s} integrations={integrations} />
                  <StateWords server={s} />
                </Stack>
              }
              label={`${building ? 'Choose' : 'Open'} ${s.display_name}`}
              onClick={() => press(s.name)}
              chooses={building}
            />
          )}
        />
      )}

      {building && (
        // Stays at the foot of the view while the list scrolls.
        <Stack style={{ position: 'sticky', bottom: '1rem', zIndex: 10 }}>
          <Card border="default" subtle>
            <CardContent padded compact>
              <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
                <Text size="supporting" weight="emphasis" role="status">
                  {chosen.size === 1 ? '1 server chosen' : `${chosen.size} servers chosen`}
                </Text>
                <Stack direction="horizontal" align="center" gap="snug">
                  <Button
                    variant="ghost"
                    disabled={chosen.size === 0}
                    onClick={() => setChosen(new Set())}
                  >
                    Clear
                  </Button>
                  <Button variant="outline" onClick={stopBuilding}>
                    Cancel
                  </Button>
                  <Button disabled={chosen.size === 0} onClick={() => setShowing(true)}>
                    Show config
                  </Button>
                </Stack>
              </Stack>
            </CardContent>
          </Card>
        </Stack>
      )}

      {showing && chosen.size > 0 ? (
        <BuildConfigWizard
          servers={servers}
          selected={[...chosen]}
          onClose={() => setShowing(false)}
        />
      ) : null}
      {addDialog}
    </Stack>
  );
}
