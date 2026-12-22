/** @tier 3 — budgets-page-scoped. Promote to src/components/ if a second feature needs this. */
'use client';

import { EmptyState, Stack, Tabs, TabsContent, TabsList, TabsTrigger } from '@keelgate/hades';
import { PageHeader, useIsDesktop } from '@keelgate/components';
import { StatusNotice } from '../../_components/analytics/status-notice';
import type { Grant, RoleEntry } from '../../../policy/_types/api';
import type { BudgetPrincipalsView, PrincipalIdentity } from '../../_types';
import { BudgetPrincipalsTab } from './budget-principals-tab';
import { BudgetRolesTab } from './budget-roles-tab';
import { BudgetGrantsTab } from './budget-grants-tab';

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
}: BudgetsShellProps) {
  const isDesktop = useIsDesktop();
  return (
    <Stack gap="comfortable">
      <PageHeader
        title="Budgets"
        description="Spend limits for the tenant, for roles and for individual grants, and what each principal has spent against them."
      />

      {initialError && <StatusNotice tone="error">{initialError}</StatusNotice>}

      <Tabs defaultValue="principals">
        <TabsList>
          <TabsTrigger value="principals">Principals</TabsTrigger>
          {/* The full names do not fit three across on a phone. */}
          <TabsTrigger value="roles">{isDesktop ? 'Role Budgets' : 'Roles'}</TabsTrigger>
          <TabsTrigger value="grants">{isDesktop ? 'Grant Budgets' : 'Grants'}</TabsTrigger>
        </TabsList>

        <TabsContent value="principals">
          <BudgetPrincipalsTab principals={principals} capDeclared={capDeclared} />
        </TabsContent>

        <TabsContent value="roles">
          {rolesError ? (
            <EmptyState icon="lock" title="Role budgets unavailable" description={rolesError} />
          ) : (
            <BudgetRolesTab roles={roles} />
          )}
        </TabsContent>

        <TabsContent value="grants">
          {grantsError ? (
            <EmptyState icon="lock" title="Grant budgets unavailable" description={grantsError} />
          ) : (
            <BudgetGrantsTab grants={grants} identities={identities} />
          )}
        </TabsContent>
      </Tabs>
    </Stack>
  );
}
