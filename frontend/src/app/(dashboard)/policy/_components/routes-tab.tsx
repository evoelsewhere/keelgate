'use client';

import { useMemo } from 'react';
import { Alert, DataTable, EmptyState, Icon, Stack, Text, TruncatingBadge } from '@keelgate/hades';
import type { DataTableColumn } from '@keelgate/hades';
import type { RouteRegistration } from '../_types';
import {
  PageHeader,
  RecordCard,
  RecordList,
  ScopeChip,
  scopeColumnFilter,
  useIsDesktop,
} from '@keelgate/components';
import { PolicyNote } from './policy-note';

interface RoutesTabProps {
  initialRegistrations: RouteRegistration[];
  initialError: string | null;
}

interface FlatRoute {
  service: string;
  tenantId: string;
  pathPrefix: string;
  method: string;
  requiredScope: string;
}

function routeMatches(r: FlatRoute, q: string): boolean {
  const lower = q.toLowerCase();
  return (
    r.pathPrefix.toLowerCase().includes(lower) ||
    r.requiredScope.toLowerCase().includes(lower) ||
    r.service.toLowerCase().includes(lower)
  );
}

const routeKey = (r: FlatRoute) => `${r.service}-${r.method}-${r.pathPrefix}-${r.requiredScope}`;

export function RoutesTab({ initialRegistrations, initialError }: RoutesTabProps) {
  const isDesktop = useIsDesktop();
  const flatRoutes = useMemo(() => {
    const rows: FlatRoute[] = [];
    for (const reg of initialRegistrations) {
      for (const route of reg.routes) {
        rows.push({
          service: reg.service,
          tenantId: reg.tenant_id || 'global',
          pathPrefix: route.path_prefix,
          method: route.method,
          requiredScope: route.required_scope,
        });
      }
    }
    return rows;
  }, [initialRegistrations]);

  const serviceOptions = useMemo(
    () =>
      Array.from(new Set(flatRoutes.map((r) => r.service)))
        .sort()
        .map((s) => ({ value: s, label: s })),
    [flatRoutes],
  );

  const methodOptions = useMemo(
    () =>
      Array.from(new Set(flatRoutes.map((r) => r.method)))
        .sort()
        .map((m) => ({ value: m, label: m })),
    [flatRoutes],
  );

  const columns = useMemo<DataTableColumn<FlatRoute>[]>(
    () => [
      {
        id: 'service',
        header: 'Service',
        gridWidth: '12rem',
        minWidth: '9rem',
        sortable: true,
        sortAccessor: (r) => r.service,
        filter: {
          mode: 'client',
          options: serviceOptions,
          filterFn: (r, selected) => selected.has(r.service),
        },
        cell: (r) => (
          // Service names are open-ended, so the badge truncates (full name on hover).
          <Stack direction="horizontal" minWidth="none">
            <TruncatingBadge label={r.service} variant="elevated" textColor="foreground" />
          </Stack>
        ),
      },
      {
        id: 'method',
        header: 'Method',
        gridWidth: '5rem',
        minWidth: '4.5rem',
        sortable: true,
        sortAccessor: (r) => r.method,
        filter: {
          mode: 'client',
          options: methodOptions,
          filterFn: (r, selected) => selected.has(r.method),
        },
        cell: (r) => (
          <Text size="micro" mono weight="strong">
            {r.method}
          </Text>
        ),
      },
      {
        id: 'pathPrefix',
        header: 'Path Prefix',
        gridWidth: 'minmax(0, 2fr)',
        minWidth: '10rem',
        sortable: true,
        sortAccessor: (r) => r.pathPrefix,
        cell: (r) => (
          <Text size="micro" mono color="subtle">
            {r.pathPrefix}
          </Text>
        ),
      },
      {
        id: 'requiredScope',
        header: 'Required Scope',
        gridWidth: 'minmax(0, 2fr)',
        minWidth: '12rem',
        sortable: true,
        sortAccessor: (r) => r.requiredScope,
        filter: scopeColumnFilter(flatRoutes, (r) => [r.requiredScope]),
        cell: (r) => <ScopeChip scope={r.requiredScope} />,
      },
    ],
    [serviceOptions, methodOptions, flatRoutes],
  );

  const header = (
    <>
      <PageHeader
        title="Routes"
        description="Registered route→scope mappings across all services."
      />
      <PolicyNote>
        <Text size="caption" color="muted">
          Services register their route→scope mappings at startup. This is the source of truth for
          what scope is required to call each endpoint, compiled into OPA bundles and enforced by
          the enforcement proxy and by each service.
        </Text>
      </PolicyNote>
    </>
  );

  if (flatRoutes.length === 0 && !initialError) {
    return (
      <Stack gap="comfortable">
        {header}
        <EmptyState
          icon="route"
          title="No routes registered"
          description="Routes are registered by services at startup. Once a service declares its route→scope mappings, they will appear here."
        />
      </Stack>
    );
  }

  return (
    <Stack gap="comfortable">
      {header}

      {initialError && (
        <Alert variant="error">
          <Icon name="triangle-alert" color="status-error" />
          <Text size="caption" color="status-error">
            {initialError}
          </Text>
        </Alert>
      )}

      {isDesktop ? (
        <DataTable
          data={flatRoutes}
          columns={columns}
          getRowKey={routeKey}
          noun="routes"
          searchPlaceholder="Search routes…"
          searchFn={routeMatches}
          defaultSortId="service"
          defaultSortDir="asc"
          emptyMessage="No routes registered."
          filteredEmptyMessage="No routes match your filters."
        />
      ) : (
        <RecordList
          data={flatRoutes}
          getRowKey={routeKey}
          noun="routes"
          searchPlaceholder="Search routes…"
          searchFn={routeMatches}
          emptyMessage="No routes registered."
          filteredEmptyMessage="No routes match your search."
          renderItem={(r) => (
            <RecordCard
              title={r.pathPrefix}
              mono
              subtitle={r.service}
              trailing={
                <Text size="micro" mono weight="strong">
                  {r.method}
                </Text>
              }
              footer={
                <Stack direction="horizontal" minWidth="none">
                  <Stack align="stretch" minWidth="none" overflow="hidden">
                    <ScopeChip scope={r.requiredScope} />
                  </Stack>
                </Stack>
              }
            />
          )}
        />
      )}
    </Stack>
  );
}
