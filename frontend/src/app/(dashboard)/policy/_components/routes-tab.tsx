'use client';

/**
 * @tier 3 — policy-scoped. The routes the services registered: which scope a caller needs for each
 * method and path. A table, and rows below the width a table needs.
 */

import { Card, CopyButton, EmptyState, Stack, Text } from '@keelgate/hades';
import {
  PageHeader,
  RecordCard,
  RecordList,
  SmartTable,
  scopeColumnFilter,
  useFitsTable,
  type DataTableColumn,
} from '@keelgate/components';
import type { RouteRegistration } from '../_types';
import { DidNotLoad } from './did-not-load';

export const ROUTES_DESCRIPTION = 'The scope each call to the platform needs.';

const ABOUT =
  'Each service registers its routes when it starts: the scope a caller needs for every method and path. The policy service and the enforcement proxy enforce this list.';

interface RoutesTabProps {
  initialRegistrations: RouteRegistration[];
  initialError: string | null;
}

interface Route {
  service: string;
  method: string;
  path: string;
  scope: string;
}

const routeKey = (r: Route) => `${r.service} ${r.method} ${r.path} ${r.scope}`;

const matches = (r: Route, q: string) =>
  [r.path, r.scope, r.service, r.method].some((v) => v.toLowerCase().includes(q));

/** A path and a scope are single tokens: they may break anywhere. */
const BREAK = { overflowWrap: 'anywhere' } as const;

/** The scope in full, ready to copy exactly. */
function Scope({ route }: { route: Route }) {
  return (
    <Stack
      direction="horizontal"
      align="center"
      gap="tight"
      minWidth="none"
      onClick={(e) => e.stopPropagation()}
    >
      <Stack minWidth="none">
        <Text size="caption" mono style={BREAK}>
          {route.scope}
        </Text>
      </Stack>
      <CopyButton value={route.scope} label={`Copy the scope ${route.scope}`} />
    </Stack>
  );
}

const options = (routes: Route[], value: (r: Route) => string) =>
  [...new Set(routes.map(value))].sort().map((v) => ({ value: v, label: v }));

function columnsFor(routes: Route[]): DataTableColumn<Route>[] {
  return [
    {
      id: 'service',
      header: 'Service',
      gridWidth: '12rem',
      minWidth: '9rem',
      locked: true,
      sortable: true,
      sortAccessor: (r) => r.service,
      filter: {
        mode: 'client',
        options: options(routes, (r) => r.service),
        filterFn: (r, chosen) => chosen.has(r.service),
      },
      cell: (r) => (
        <Text size="supporting" truncate title={r.service}>
          {r.service}
        </Text>
      ),
    },
    {
      id: 'method',
      header: 'Method',
      gridWidth: '7rem',
      minWidth: '6rem',
      sortable: true,
      sortAccessor: (r) => r.method,
      filter: {
        mode: 'client',
        options: options(routes, (r) => r.method),
        filterFn: (r, chosen) => chosen.has(r.method),
      },
      cell: (r) => (
        <Text size="caption" mono>
          {r.method}
        </Text>
      ),
    },
    {
      id: 'path',
      header: 'Path',
      gridWidth: 'minmax(0, 1fr)',
      minWidth: '14rem',
      sortable: true,
      sortAccessor: (r) => r.path,
      wrap: true,
      cell: (r) => (
        <Text size="caption" mono color="muted" style={BREAK}>
          {r.path}
        </Text>
      ),
    },
    {
      id: 'scope',
      header: 'Scope',
      gridWidth: 'minmax(0, 1fr)',
      minWidth: '16rem',
      sortable: true,
      sortAccessor: (r) => r.scope,
      wrap: true,
      filter: scopeColumnFilter(routes, (r) => [r.scope]),
      cell: (r) => <Scope route={r} />,
    },
  ];
}

export function RoutesTab({ initialRegistrations, initialError }: RoutesTabProps) {
  const fits = useFitsTable();
  const routes: Route[] = initialRegistrations.flatMap((reg) =>
    reg.routes.map((route) => ({
      service: reg.service,
      method: route.method,
      path: route.path_prefix,
      scope: route.required_scope,
    })),
  );

  const shared = {
    data: routes,
    getRowKey: routeKey,
    noun: 'routes',
    searchPlaceholder: 'Search routes…',
    searchFn: matches,
    filteredEmptyMessage: 'No routes match',
  };

  return (
    <Stack gap="comfortable">
      <PageHeader title="Routes" description={ROUTES_DESCRIPTION} about={ABOUT} />

      {initialError !== null ? (
        <DidNotLoad title="Routes did not load" description={initialError} />
      ) : routes.length === 0 ? (
        <Card>
          <EmptyState
            bare
            icon="route"
            title="No routes yet"
            description="Services register their routes when they start."
          />
        </Card>
      ) : fits ? (
        <SmartTable
          {...shared}
          tableId="policyRoutes"
          columns={columnsFor(routes)}
          defaultSortId="service"
          defaultSortDir="asc"
        />
      ) : (
        <RecordList
          {...shared}
          sortBy={(r) => `${r.service} ${r.path}`}
          renderItem={(r) => (
            <RecordCard
              title={r.service}
              subtitle={
                // The path wraps: it is what tells two routes apart.
                <Text size="caption" mono color="muted" style={BREAK}>
                  {r.path}
                </Text>
              }
              trailing={
                <Text size="caption" mono>
                  {r.method}
                </Text>
              }
              footer={<Scope route={r} />}
            />
          )}
        />
      )}
    </Stack>
  );
}
