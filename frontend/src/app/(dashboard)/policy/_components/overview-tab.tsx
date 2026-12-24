'use client';

/**
 * @tier 3 — policy-scoped. The Policy overview: whether the policy is live, a way to check a
 * decision, the figures that open the other policy pages, and the newest grants.
 */

import type { ReactNode } from 'react';
import Link from 'next/link';
import {
  Alert,
  Anchor,
  Button,
  DataTable,
  EmptyState,
  MetricStrip,
  Stack,
  StatusDot,
  Text,
  type DataTableColumn,
  type Metric,
  type StatusDotProps,
} from '@keelgate/hades';
import {
  LocalTime,
  PageHeader,
  PrincipalBadge,
  RecordCard,
  RecordCardList,
  ScopeChipList,
  TimeAgo,
  useFitsTable,
} from '@keelgate/components';
import { APP_ROUTES, type AppRoute } from '@keelgate/lib/routing';
import { fmtDateTime } from '@keelgate/utils';
import type {
  PATAttributionEntry,
  PATGrantAttribution,
} from '../../model-gateway/_services/tokens-server';
import { OverviewSections } from './overview-sections';
import type {
  Grant,
  RouteRegistration,
  ScopeEntryWithUsage,
  StatsResponse,
  TenantBundleStatus,
} from '../_types';
import { grantName, resolveGrantIdentity, type GrantSource } from '../_utils/grant-identity';
import { DidNotLoad } from './did-not-load';

// ── Is the policy live ───────────────────────────────────────────────────────

interface Status {
  state: 'live' | 'behind' | 'refusing' | 'unknown';
  label: string;
  dot: NonNullable<StatusDotProps['status']>;
}

/**
 * A tenant is `current` when its last build succeeded, `failing` while the last good one is still
 * enforced, and `denied` once every request is refused. `stale` comes from an older instance during
 * an upgrade. The stats hold the reader's own tenant, or nothing before its first build.
 */
export function policyStatus(tenants: TenantBundleStatus[]): Status {
  const has = (...states: string[]) => tenants.some((t) => states.includes(t.status));
  if (has('denied')) return { state: 'refusing', label: 'Refusing all requests', dot: 'error' };
  if (has('failing', 'stale'))
    return { state: 'behind', label: 'Changes not live', dot: 'degraded' };
  if (tenants.length > 0 && tenants.every((t) => t.status === 'current'))
    return { state: 'live', label: 'Live', dot: 'healthy' };
  return { state: 'unknown', label: 'Unknown', dot: 'idle' };
}

const At = ({ at }: { at: string }) => <LocalTime at={at} format={fmtDateTime} />;

/** Why the policy is not live and what still works. Nothing while it is, or while that is unknown. */
function NotLive({ status, lastBuilt }: { status: Status; lastBuilt: string | undefined }) {
  if (status.state !== 'behind' && status.state !== 'refusing') return null;
  const refusing = status.state === 'refusing';
  return (
    <Alert variant={refusing ? 'error' : 'warning'}>
      <Stack gap="snug" minWidth="none">
        <Text size="supporting" weight="emphasis">
          {refusing ? 'Every request is refused' : 'Recent changes are not live yet'}
        </Text>
        <Text size="supporting" color="muted">
          {refusing ? (
            <>
              The policy did not build, so nothing is allowed until it does.{' '}
              {lastBuilt ? (
                <>
                  It last built on <At at={lastBuilt} />.
                </>
              ) : (
                'It has not built since the policy service started.'
              )}
            </>
          ) : (
            <>
              The last build failed. Requests are still decided by the policy built
              {lastBuilt ? (
                <>
                  {' '}
                  on <At at={lastBuilt} />
                </>
              ) : (
                ' before it'
              )}
              .
            </>
          )}{' '}
          The policy service’s log says why.
        </Text>
      </Stack>
    </Alert>
  );
}

// ── Figures ──────────────────────────────────────────────────────────────────

/** A figure's note with the link to its page under it. */
function Hint({
  note,
  title = note,
  link,
  href,
}: {
  note?: string;
  /** What the note leaves out, for its tooltip. */
  title?: string;
  link: string;
  href: AppRoute;
}) {
  return (
    <>
      {note !== undefined && (
        <Text
          as="span"
          size="supporting"
          color="subtle"
          truncate
          title={title}
          style={{ display: 'block' }}
        >
          {note}
        </Text>
      )}
      <Anchor asChild size="sm">
        <Link href={href}>{link}</Link>
      </Anchor>
    </>
  );
}

const count = (n: number, one: string, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;

const PRINCIPAL_NOUNS: Record<string, [string, string]> = {
  AGENT: ['agent', 'agents'],
  HUMAN: ['person', 'people'],
  PAT: ['API key', 'API keys'],
  SERVICE: ['trigger', 'triggers'],
};

/** "3 agents, 6 others", with every group in the tooltip: the strip has one line for it. */
function byPrincipal(counts: Record<string, number>): { note: string; title: string } | undefined {
  const groups = Object.entries(counts)
    .filter(([, n]) => n > 0)
    .sort(([, a], [, b]) => b - a);
  const words = groups.map(([type, n]) => count(n, ...(PRINCIPAL_NOUNS[type] ?? [type, type])));
  if (words.length === 0) return undefined;
  const others = groups.slice(1).reduce((sum, [, n]) => sum + n, 0);
  return {
    note: words.length > 2 ? `${words[0]}, ${count(others, 'other')}` : words.join(', '),
    title: words.join(', '),
  };
}

function metrics(
  stats: StatsResponse,
  vocabulary: ScopeEntryWithUsage[] | null,
  routes: RouteRegistration[] | null,
): Metric[] {
  const tenant = stats.bundles.tenants[0];
  const lastBuilt = tenant?.last_compiled_at;
  const unused = vocabulary?.filter((s) => s.grant_count === 0 && s.role_count === 0).length ?? 0;
  const resources = Object.keys(stats.vocabulary.by_resource_type).length;
  const services = routes === null ? undefined : new Set(routes.map((r) => r.service)).size;
  const grants = byPrincipal(stats.grants.by_principal_type);
  return [
    {
      id: 'built',
      label: 'Last built',
      value: lastBuilt ? <TimeAgo at={lastBuilt} /> : tenant ? 'Never' : 'Unknown',
      ...(lastBuilt && { hint: <At at={lastBuilt} /> }),
    },
    {
      id: 'grants',
      label: 'Grants',
      value: stats.grants.total,
      hint: <Hint {...grants} link="View grants" href={APP_ROUTES.policy.grants} />,
    },
    {
      id: 'roles',
      label: 'Roles',
      value: stats.roles.total,
      hint: (
        <Hint
          note={`${stats.roles.custom} custom`}
          link="View roles"
          href={APP_ROUTES.policy.roles}
        />
      ),
    },
    {
      id: 'scopes',
      label: 'Scopes',
      value: stats.vocabulary.total,
      hint: (
        <Hint
          note={unused > 0 ? `${unused} not used` : count(resources, 'resource type')}
          link="View scopes"
          href={APP_ROUTES.policy.vocabulary}
        />
      ),
    },
    {
      id: 'routes',
      label: 'Routes',
      value: stats.routes.total,
      hint: (
        <Hint
          {...(services !== undefined && { note: count(services, 'service') })}
          link="View routes"
          href={APP_ROUTES.policy.routes}
        />
      ),
    },
  ];
}

// ── Recent grants ────────────────────────────────────────────────────────────

export interface RecentGrants {
  grants: Grant[];
  patAttribution: Record<string, PATGrantAttribution>;
  userAttribution: Record<string, PATAttributionEntry>;
  sourceAttribution: Record<string, GrantSource>;
}

interface Row extends Grant {
  name: string;
  detail?: string;
}

function Name({ row }: { row: Row }) {
  return (
    <Stack gap="none" minWidth="none">
      <Text size="supporting" weight="emphasis" truncate title={row.principal_id}>
        {row.name}
      </Text>
      {row.detail !== undefined && (
        <Text size="caption" color="subtle" truncate title={row.detail}>
          {row.detail}
        </Text>
      )}
    </Stack>
  );
}

const COLUMNS: DataTableColumn<Row>[] = [
  {
    id: 'principal',
    header: 'Principal',
    gridWidth: 'minmax(0, 2fr)',
    minWidth: '14rem',
    cell: (row) => <Name row={row} />,
  },
  {
    id: 'type',
    header: 'Type',
    gridWidth: '8rem',
    minWidth: '8rem',
    cell: (row) => <PrincipalBadge type={row.principal_type} />,
  },
  {
    id: 'scopes',
    header: 'Scopes',
    gridWidth: 'minmax(0, 2fr)',
    minWidth: '14rem',
    cell: (row) => <ScopeChipList scopes={row.scopes} max={1} />,
  },
  {
    id: 'created',
    header: 'Created',
    gridWidth: '7rem',
    minWidth: '6rem',
    cell: (row) => (
      <Text size="supporting" color="muted">
        <LocalTime at={row.created_at} />
      </Text>
    ),
  },
];

function ViewGrants({ children }: { children: string }) {
  return (
    <Button asChild variant="ghost" size="sm">
      <Link href={APP_ROUTES.policy.grants}>{children}</Link>
    </Button>
  );
}

function Recent({ recent }: { recent: RecentGrants | null }) {
  const fits = useFitsTable();
  if (recent === null)
    return (
      <DidNotLoad title="Grants did not load" description="The policy service did not answer." />
    );
  const rows: Row[] = recent.grants.map((grant) => ({
    ...grant,
    ...grantName(
      grant,
      resolveGrantIdentity(
        grant,
        recent.patAttribution,
        recent.userAttribution,
        recent.sourceAttribution,
      ),
    ),
  }));
  if (rows.length === 0)
    return (
      <EmptyState
        icon="shield-check"
        title="No grants yet"
        description="A grant gives a person, an agent, an API key or a trigger its scopes."
        action={<ViewGrants>View grants</ViewGrants>}
      />
    );
  const title = <Text weight="emphasis">Recent grants</Text>;
  if (fits)
    return (
      <DataTable
        data={rows}
        columns={COLUMNS}
        getRowKey={(row) => row.id}
        noun="grants"
        columnToggle={false}
        toolbarTitle={title}
        toolbarActions={<ViewGrants>View all</ViewGrants>}
      />
    );
  return (
    <Stack gap="snug">
      <Stack direction="horizontal" align="center" justify="between" gap="snug">
        {title}
        <ViewGrants>View all</ViewGrants>
      </Stack>
      <RecordCardList>
        {rows.map((row) => (
          <RecordCard
            key={row.id}
            title={row.name}
            {...(row.detail !== undefined && { subtitle: row.detail })}
            trailing={<PrincipalBadge type={row.principal_type} />}
            fields={[
              {
                label: 'Created',
                value: (
                  <Text as="span" size="caption">
                    <LocalTime at={row.created_at} />
                  </Text>
                ),
              },
            ]}
            footer={<ScopeChipList scopes={row.scopes} max={1} />}
          />
        ))}
      </RecordCardList>
    </Stack>
  );
}

function Sections({ applications, children }: { applications: ReactNode; children: ReactNode }) {
  if (!applications) return <>{children}</>;
  return (
    <OverviewSections
      overview={children}
      applications={
        <Stack gap="comfortable">
          <PageHeader title="Applications" description={APPLICATIONS_DESCRIPTION} />
          {applications}
        </Stack>
      }
    />
  );
}

// ── Page ─────────────────────────────────────────────────────────────────────

export const OVERVIEW_DESCRIPTION = 'Who may do what in this tenant.';
const APPLICATIONS_DESCRIPTION =
  'What signs people in and acts for them, with the access each person has.';

const ABOUT =
  'Grants and roles are built into one policy, again after every change and every few seconds. If a build fails, the last one that worked stays in force for a while, and after that every request is refused until a build succeeds.';

export function OverviewTab({
  stats,
  recent,
  vocabulary,
  routes,
  applications,
}: {
  /** The Applications page, which shares the overview's address. */
  applications?: ReactNode;
  /** Null when the figures could not be read. */
  stats: StatsResponse | null;
  recent: RecentGrants | null;
  vocabulary: ScopeEntryWithUsage[] | null;
  routes: RouteRegistration[] | null;
}) {
  if (stats === null) {
    return (
      <Sections applications={applications}>
        <Stack gap="comfortable">
          <PageHeader title="Policy" description={OVERVIEW_DESCRIPTION} about={ABOUT} />
          <DidNotLoad
            title="Policy did not load"
            description="The policy service did not answer."
          />
        </Stack>
      </Sections>
    );
  }

  const status = policyStatus(stats.bundles.tenants);

  return (
    <Sections applications={applications}>
      <Stack gap="comfortable">
        <PageHeader
          title="Policy"
          description={OVERVIEW_DESCRIPTION}
          about={ABOUT}
          status={
            <Stack direction="horizontal" align="center" gap="snug">
              <StatusDot status={status.dot} size="sm" />
              <Text as="span" size="supporting" color="muted">
                {status.label}
              </Text>
            </Stack>
          }
          primaryAction={
            <Button asChild>
              <Link href={APP_ROUTES.policy.evaluate}>Check access</Link>
            </Button>
          }
        />
        <NotLive status={status} lastBuilt={stats.bundles.tenants[0]?.last_compiled_at} />
        <MetricStrip aria-label="Policy figures" metrics={metrics(stats, vocabulary, routes)} />
        <Recent recent={recent} />
      </Stack>
    </Sections>
  );
}
