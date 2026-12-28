/** @tier 3 — budgets-page-scoped. Promote to src/components/ if a second feature needs this. */
'use client';

import { useState } from 'react';
import { useRouter } from 'next/navigation';
import {
  Card,
  Alert,
  Button,
  EmptyState,
  MetricStrip,
  Stack,
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
} from '@keelgate/hades';
import type { Metric } from '@keelgate/hades';
import { PageHeader, PermissionHint, useIsDesktop } from '@keelgate/components';
import { fmtUsd } from '@keelgate/utils';
import { useHasScope } from '../../../_components/permissions-provider';
import type { Grant, RoleEntry, TicketLimit } from '../../../policy/_types/api';
import type { BudgetPrincipalsView, PrincipalIdentity } from '../../_types';
import { BudgetPrincipalsTab, type StateFilter } from './budget-principals-tab';
import { BudgetRolesTab } from './budget-roles-tab';
import { BudgetGrantsTab } from './budget-grants-tab';
import { TenantCapCard, TenantCapModal } from './tenant-cap-card';
import { TicketLimitCard } from './ticket-limit-card';
import { budgetState } from './budget-principal-format';

/** Checked against the backend: per window the highest of the roles' and grants' limits applies. */
const ABOUT =
  'For each period, a caller’s limit is the highest limit among their roles and grants. Shared team budgets and the tenant cap are limits of their own: requests stop when any one of them is reached.';

/** Whole dollars from a hundred up, so the figure fits its cell on a phone. */
const spendFigure = (usd: number) =>
  usd >= 100 ? `$${Math.round(usd).toLocaleString('en-US')}` : fmtUsd(usd);

interface BudgetsShellProps {
  principals: BudgetPrincipalsView | null;
  roles: RoleEntry[];
  grants: Grant[];
  identities: Record<string, PrincipalIdentity>;
  initialError: string | null;
  /** Why the roles or grants could not be read; shown in that tab instead of an empty table. */
  rolesError?: string | null;
  grantsError?: string | null;
  /** The tenant budget is declared on the tenant's resource. */
  capDeclared?: boolean;
  /** What all runs of one ticket may cost together, null when nothing limits it. */
  ticketLimit?: TicketLimit | null;
  /** The ticket limit could not be read. */
  ticketLimitUnread?: boolean;
}

export function BudgetsShell({
  principals,
  roles,
  grants,
  identities,
  initialError,
  rolesError = null,
  grantsError = null,
  capDeclared = false,
  ticketLimit = null,
  ticketLimitUnread = false,
}: BudgetsShellProps) {
  const router = useRouter();
  const isDesktop = useIsDesktop();
  const canWrite = useHasScope('platform:budgets:write');
  const [tab, setTab] = useState('callers');
  const [filter, setFilter] = useState<StateFilter | null>(null);
  const [editingCap, setEditingCap] = useState(false);

  const rows = principals?.data ?? [];
  const cap = principals?.tenant_cap ?? null;
  const count = (state: string) => rows.filter((p) => budgetState(p) === state).length;
  const blocked = count('blocked');
  const near = count('near');

  // A figure narrows the callers' list; pressed again, it lets go.
  const figure = (state: StateFilter) => ({
    selected: filter === state,
    onSelect: () => {
      setTab('callers');
      setFilter((now) => (now === state ? null : state));
    },
  });
  const metrics: Metric[] = [
    {
      id: 'blocked',
      label: 'Blocked',
      value: blocked,
      ...(blocked > 0 && { tone: 'error' as const, hint: 'At their limit' }),
      ...figure('blocked'),
    },
    {
      id: 'near',
      label: 'Near limit',
      value: near,
      ...(near > 0 && { tone: 'degraded' as const, hint: '80% or more' }),
      ...figure('near'),
    },
    ...(isDesktop
      ? [{ id: 'budgeted', label: 'With a budget', value: rows.filter((p) => p.has_limit).length }]
      : []),
    {
      id: 'spend',
      label: 'Spend this month',
      value: spendFigure(principals?.tenant_spend_usd ?? 0),
    },
  ];

  const unavailable = (reason: string) => (
    <EmptyState
      icon="lock"
      title="Budgets of roles and grants did not load"
      description={reason}
      action={
        <Button variant="outline" onClick={() => router.refresh()}>
          Try again
        </Button>
      }
    />
  );

  return (
    <Stack gap="comfortable">
      <PageHeader
        title="Budgets"
        about={ABOUT}
        description="What the tenant and each caller may spend, and what they have spent."
        actions={
          cap ? (
            <PermissionHint
              allowed={canWrite && !capDeclared}
              action={capDeclared ? 'change a cap managed in git' : 'change the tenant cap'}
            >
              <Button
                variant="outline"
                disabled={!canWrite || capDeclared}
                onClick={() => setEditingCap(true)}
              >
                Edit tenant cap
              </Button>
            </PermissionHint>
          ) : undefined
        }
      />

      {principals && (
        <Stack gap="cozy">
          {cap?.reached && (
            <Alert variant="error">
              The tenant cap is reached. Every request of the tenant is blocked until the next
              period or a higher cap.
            </Alert>
          )}
          <Card column divide>
            <TenantCapCard
              cap={cap}
              declared={capDeclared}
              canWrite={canWrite}
              onEdit={() => setEditingCap(true)}
            />
            <TicketLimitCard
              limit={ticketLimit}
              unread={ticketLimitUnread}
              canWrite={canWrite}
              onSaved={() => router.refresh()}
            />
          </Card>
          <MetricStrip aria-label="Budget figures" metrics={metrics} />
        </Stack>
      )}

      <Tabs value={tab} onValueChange={setTab}>
        <TabsList>
          <TabsTrigger value="callers">Callers</TabsTrigger>
          <TabsTrigger value="roles">Roles</TabsTrigger>
          <TabsTrigger value="grants">Grants</TabsTrigger>
        </TabsList>

        <TabsContent value="callers">
          <BudgetPrincipalsTab
            principals={principals}
            error={initialError}
            onRetry={() => router.refresh()}
            filter={filter}
            onClearFilter={() => setFilter(null)}
          />
        </TabsContent>

        <TabsContent value="roles">
          {rolesError ? (
            unavailable(rolesError)
          ) : (
            <BudgetRolesTab roles={roles} callers={principals?.data ?? null} />
          )}
        </TabsContent>

        <TabsContent value="grants">
          {grantsError ? (
            unavailable(grantsError)
          ) : (
            <BudgetGrantsTab grants={grants} identities={identities} />
          )}
        </TabsContent>
      </Tabs>

      {editingCap && (
        <TenantCapModal
          cap={cap}
          onClose={() => setEditingCap(false)}
          onSaved={() => {
            setEditingCap(false);
            router.refresh();
          }}
        />
      )}
    </Stack>
  );
}
