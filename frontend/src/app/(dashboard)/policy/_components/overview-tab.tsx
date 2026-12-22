'use client';

import { useMemo } from 'react';
import Link from 'next/link';
import {
  Alert,
  Badge,
  Button,
  Card,
  CardContent,
  CardFooter,
  CardHeader,
  CardTitle,
  DataTable,
  Grid,
  Heading,
  Icon,
  Progress,
  Separator,
  Stack,
  StatCard,
  StatusDot,
  Text,
} from '@keelgate/hades';
import type { DataTableColumn, StatusDotProps } from '@keelgate/hades';
import {
  LocalTime,
  PageHeader,
  PrincipalBadge,
  principalLabel,
  RecordCard,
  RecordCardList,
  ScopeChipList,
  useIsDesktop,
} from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { fmtDateTime } from '@keelgate/utils';
import type {
  Grant,
  RoleEntry,
  RouteRegistration,
  ScopeEntryWithUsage,
  StatsResponse,
  TenantBundleStatus,
} from '../_types';
import { QuickLinkCard } from './quick-link-card';

type Dot = NonNullable<StatusDotProps['status']>;

const BUNDLE_BADGE = {
  current: { dot: 'healthy', label: 'Bundles Current' },
  failing: { dot: 'degraded', label: 'Bundle Failing' },
  denied: { dot: 'error', label: 'Bundle Denied' },
  stale: { dot: 'degraded', label: 'Bundle Stale' },
  unknown: { dot: 'degraded', label: 'Bundle Status Unknown' },
  none: { dot: 'idle', label: 'No Bundles' },
} as const satisfies Record<string, { dot: Dot; label: string }>;

const PROBLEM_STATES = ['denied', 'failing', 'stale'] as const;

function bundleBadge(status: string) {
  if (status === 'current') return BUNDLE_BADGE.current;
  return BUNDLE_BADGE[PROBLEM_STATES.find((state) => state === status) ?? 'unknown'];
}

/** Only report healthy when every listed tenant reports current. */
function bundleHeader(tenants: TenantBundleStatus[]) {
  if (!tenants.length) return BUNDLE_BADGE.none;
  if (tenants.every((t) => t.status === 'current')) return BUNDLE_BADGE.current;
  const worst = PROBLEM_STATES.find((state) => tenants.some((t) => t.status === state));
  return BUNDLE_BADGE[worst ?? 'unknown'];
}

/** The ring and its legend read best with the biggest part first. */
function largestFirst<T extends { value: number }>(items: T[]): T[] {
  return [...items].sort((a, b) => b.value - a.value);
}

/** "View all" under a figure: a link with a button's hit area, 40px tall below `lg`. */
function ViewAll({ href, children = 'View all' }: { href: string; children?: string }) {
  return (
    <Button asChild variant="ghost" size="sm" responsiveSize="lg">
      <Link href={href}>
        {children}
        <Icon name="arrow-right" size="2xs" />
      </Link>
    </Button>
  );
}

/** The part of a principal ID that tells grants apart is its end, so a long ID is shortened to its last path segment. */
function shortId(id: string): string {
  const tail = id.slice(id.lastIndexOf('/') + 1);
  return tail === '' ? id : tail;
}

const GRANT_COLUMNS: DataTableColumn<Grant>[] = [
  {
    id: 'principal',
    header: 'Principal',
    gridWidth: 'minmax(0, 2fr)',
    minWidth: '10rem',
    cell: (g) => (
      <Text size="caption" mono truncate title={g.principal_id}>
        {shortId(g.principal_id)}
      </Text>
    ),
  },
  {
    id: 'type',
    header: 'Type',
    gridWidth: '7rem',
    minWidth: '6rem',
    cell: (g) => <PrincipalBadge type={g.principal_type} />,
  },
  {
    id: 'scopes',
    header: 'Scopes',
    gridWidth: 'minmax(0, 3fr)',
    minWidth: '14rem',
    wrap: true,
    cell: (g) => <ScopeChipList scopes={g.scopes} maxRows={2} />,
  },
  {
    id: 'created',
    header: 'Created',
    gridWidth: '6rem',
    minWidth: '5.5rem',
    cell: (g) => (
      <Text size="caption" color="subtle">
        <LocalTime at={g.created_at} />
      </Text>
    ),
  },
];

interface OverviewTabProps {
  stats: StatsResponse | null;
  recentGrants: Grant[];
  roles: RoleEntry[];
  vocabulary: ScopeEntryWithUsage[];
  routes: RouteRegistration[];
}

export function OverviewTab({ stats, recentGrants, roles, vocabulary, routes }: OverviewTabProps) {
  const isDesktop = useIsDesktop();
  const scopeCoverage = useMemo(() => {
    const total = vocabulary.length;
    const used = vocabulary.filter((s) => s.grant_count > 0 || s.role_count > 0).length;
    const unused = total - used;
    return { total, used, unused, pct: total > 0 ? Math.round((used / total) * 100) : 0 };
  }, [vocabulary]);

  const totalRouteCount = useMemo(() => {
    return routes.reduce((sum, reg) => sum + reg.routes.length, 0);
  }, [routes]);

  const routesByService = useMemo(
    () => largestFirst(routes.map((reg) => ({ label: reg.service, value: reg.routes.length }))),
    [routes],
  );

  if (!stats) {
    return (
      <Stack gap="comfortable">
        <PageHeader title="Policy Engine" />
        <Alert variant="error">
          <Icon name="triangle-alert" color="status-error" />
          <Text size="caption" color="status-error">
            Unable to load policy stats. The policy service may be unavailable.
          </Text>
        </Alert>
      </Stack>
    );
  }

  const header = bundleHeader(stats.bundles.tenants);

  return (
    <Stack gap="comfortable">
      <PageHeader
        title="Policy Engine"
        description="Manage grants, roles, and authorization policies for your tenant."
        actions={
          <Badge variant="outline" size="md">
            <StatusDot status={header.dot} size="sm" />
            {header.label}
          </Badge>
        }
      />

      {/* What to look at first: whether the policy is live, and how much of the vocabulary is in use. */}
      <Grid cols={{ base: 1, lg: 2 }} gap="comfortable">
        <Card column>
          <CardHeader compact icon={<Icon name="file-check" />}>
            <CardTitle>Bundle Status</CardTitle>
          </CardHeader>
          <CardContent>
            <Stack gap="snug">
              <Text size="caption" color="muted">
                OPA policy bundles compiled per tenant. Bundles are rebuilt on every grant, role, or
                route change, and every few seconds. A failing tenant keeps its last good bundle. A
                denied bundle refuses every request from the tenant until its rebuild succeeds.
              </Text>
              <Separator />
              {stats.bundles.tenants.length > 0 ? (
                stats.bundles.tenants.map((tenant) => (
                  <Stack
                    key={tenant.tenant_id}
                    direction="horizontal"
                    align="center"
                    justify="between"
                    gap="snug"
                    wrap
                  >
                    <Stack grow minWidth="none">
                      <Text size="caption" mono truncate title={tenant.tenant_id}>
                        {tenant.tenant_id}
                      </Text>
                    </Stack>
                    <Stack direction="horizontal" align="center" gap="snug">
                      <Text size="caption" color="subtle">
                        {tenant.last_compiled_at ? (
                          <LocalTime at={tenant.last_compiled_at} format={fmtDateTime} />
                        ) : (
                          'never'
                        )}
                      </Text>
                      <Stack direction="horizontal" align="center" gap="tight">
                        <StatusDot status={bundleBadge(tenant.status).dot} size="sm" />
                        <Text size="caption" weight="emphasis">
                          {tenant.status}
                        </Text>
                      </Stack>
                    </Stack>
                  </Stack>
                ))
              ) : (
                <Text size="caption" color="subtle">
                  No bundles compiled yet.
                </Text>
              )}
            </Stack>
          </CardContent>
        </Card>

        <Card column>
          <CardHeader compact icon={<Icon name="library" />}>
            <CardTitle>Scope Coverage</CardTitle>
          </CardHeader>
          <CardContent grow>
            <Stack gap="snug">
              <Stack direction="horizontal" align="baseline" gap="snug">
                <Heading variant="metric">{scopeCoverage.pct}%</Heading>
                <Text size="caption" color="muted" tabular>
                  {scopeCoverage.used} of {scopeCoverage.total} scopes assigned
                </Text>
              </Stack>
              <Progress label="Scope coverage" value={scopeCoverage.pct} max={100} size="sm" />
              <Text size="caption" color="muted">
                Scopes assigned to at least one grant or role vs unassigned scopes in the
                vocabulary.
              </Text>
              {scopeCoverage.unused > 0 && (
                <Stack direction="horizontal" align="center" gap="tight">
                  <StatusDot status="degraded" size="sm" />
                  <Text size="caption" weight="emphasis" tabular>
                    {scopeCoverage.unused} unused
                  </Text>
                </Stack>
              )}
            </Stack>
          </CardContent>
          <CardFooter compact justify="end">
            <ViewAll href={APP_ROUTES.policy.vocabulary}>View vocabulary</ViewAll>
          </CardFooter>
        </Card>
      </Grid>

      {/* KPI Cards */}
      <Grid cols={{ base: 1, sm: 2, lg: 4 }} gap="comfortable">
        <StatCard
          icon={<Icon name="shield-check" size="xs" />}
          label="Grants"
          value={stats.grants.total}
          footer={<ViewAll href={APP_ROUTES.policy.grants} />}
          breakdown={largestFirst(
            Object.entries(stats.grants.by_principal_type).map(([type, count]) => ({
              label: principalLabel(type),
              value: count,
            })),
          )}
        />
        <StatCard
          icon={<Icon name="user-check" size="xs" />}
          label="Roles"
          value={stats.roles.total}
          footer={<ViewAll href={APP_ROUTES.policy.roles} />}
          breakdown={largestFirst([
            { label: 'Reserved', value: stats.roles.reserved },
            { label: 'Custom', value: stats.roles.custom },
          ])}
        />
        <StatCard
          icon={<Icon name="library" size="xs" />}
          label="Vocabulary"
          value={stats.vocabulary.total}
          footer={<ViewAll href={APP_ROUTES.policy.vocabulary} />}
          breakdown={largestFirst(
            Object.entries(stats.vocabulary.by_resource_type).map(([type, count]) => ({
              label: type,
              value: count,
            })),
          )}
        />
        <StatCard
          icon={<Icon name="route" size="xs" />}
          label="Routes"
          value={totalRouteCount}
          footer={<ViewAll href={APP_ROUTES.policy.routes} />}
          breakdown={routesByService}
        />
      </Grid>

      {/* Recent Grants */}
      {recentGrants.length > 0 && (
        <Stack gap="snug">
          <Stack direction="horizontal" align="center" justify="between" gap="snug">
            <Heading variant="section">Recent grants</Heading>
            <ViewAll href={APP_ROUTES.policy.grants}>View all grants</ViewAll>
          </Stack>
          {isDesktop ? (
            <DataTable
              data={recentGrants}
              columns={GRANT_COLUMNS}
              getRowKey={(g) => g.id}
              noun="grants"
              columnToggle={false}
              toolbarTitle={`${recentGrants.length} most recent`}
              emptyMessage="No grants yet."
            />
          ) : (
            <RecordCardList>
              {recentGrants.map((grant) => (
                <RecordCard
                  key={grant.id}
                  title={shortId(grant.principal_id)}
                  mono
                  trailing={<PrincipalBadge type={grant.principal_type} />}
                  fields={[
                    {
                      label: 'Created',
                      value: (
                        <Text as="span" size="caption" truncate>
                          <LocalTime at={grant.created_at} />
                        </Text>
                      ),
                    },
                  ]}
                  footer={<ScopeChipList scopes={grant.scopes} maxRows={2} />}
                />
              ))}
            </RecordCardList>
          )}
        </Stack>
      )}

      {/* Role summary */}
      {roles.length > 0 && (
        <Card column>
          <CardHeader compact icon={<Icon name="user-check" />}>
            <CardTitle>Roles</CardTitle>
          </CardHeader>
          <CardContent>
            <Stack gap="snug">
              <Text size="caption" color="muted">
                OIDC role→scope mappings. Reserved roles are maintained by the platform.
              </Text>
              <Separator />
              <Stack direction="horizontal" gap="tight" wrap>
                {roles.map((role) => {
                  const isReserved = role.reserved === true;
                  return (
                    <Badge
                      key={role.id}
                      shape="pill"
                      size="lg"
                      variant={isReserved ? 'reserved' : 'elevated'}
                      mono
                    >
                      {role.role}
                      <Text as="span" size="micro" color="subtle" mono={false}>
                        {(role.scopes ?? []).length}
                      </Text>
                    </Badge>
                  );
                })}
              </Stack>
            </Stack>
          </CardContent>
          <CardFooter compact justify="end">
            <ViewAll href={APP_ROUTES.policy.roles}>Manage roles</ViewAll>
          </CardFooter>
        </Card>
      )}

      {/* Quick Links */}
      <Grid cols={{ base: 1, sm: 2, lg: 4 }} gap="comfortable">
        <QuickLinkCard
          icon={<Icon name="shield-check" />}
          title="Manage Grants"
          description="Create and revoke grants for people, and see what agents, triggers, and tokens hold."
          href={APP_ROUTES.policy.grants}
        />
        <QuickLinkCard
          icon={<Icon name="user-check" />}
          title="Manage Roles"
          description="Map OIDC roles to platform scopes for role-based access control."
          href={APP_ROUTES.policy.roles}
        />
        <QuickLinkCard
          icon={<Icon name="route" />}
          title="View Routes"
          description="See registered route→scope mappings across all services."
          href={APP_ROUTES.policy.routes}
        />
        <QuickLinkCard
          icon={<Icon name="flask" />}
          title="Evaluate"
          description="Look up effective scopes and dry-run policy decisions."
          href={APP_ROUTES.policy.evaluate}
        />
      </Grid>
    </Stack>
  );
}
