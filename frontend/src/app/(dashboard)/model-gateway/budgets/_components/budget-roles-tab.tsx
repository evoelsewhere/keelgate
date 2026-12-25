/** @tier 3 — budgets-page-scoped. The budget each role gives its members. */
'use client';

import { useState } from 'react';
import { useRouter } from 'next/navigation';
import { Badge, Button, Stack, Text } from '@keelgate/hades';
import {
  ManagedInGitBadge,
  PermissionHint,
  RecordCard,
  RecordList,
  SmartTable,
  useFitsTable,
} from '@keelgate/components';
import type { DataTableColumn } from '@keelgate/components';
import { isDeclared, managedInGit } from '@keelgate/lib/declarative';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { useHasScope, useTenantLocked } from '../../../_components/permissions-provider';
import { updateRoleBudgetAction } from '../../../policy/_actions/roles';
import type { RoleEntry } from '../../../policy/_types/api';
import type { BudgetPrincipalRow } from '../../_types';
import { BudgetEditModal } from './budget-edit-modal';
import { limitWords } from './budget-principal-format';

const budgetWords = (r: RoleEntry) =>
  r.budget?.limit_usd
    ? `${limitWords(r.budget.limit_usd, r.budget.reset_cadence)}${r.budget.pooled ? ', shared by the team' : ''}`
    : 'No budget';

interface BudgetRolesTabProps {
  roles: RoleEntry[];
  /** The callers of the period, which say who a role's budget has reached. Null when they did not load. */
  callers?: BudgetPrincipalRow[] | null;
}

export function BudgetRolesTab({ roles, callers = [] }: BudgetRolesTabProps) {
  const router = useRouter();
  const canWrite = useHasScope('platform:budgets:write');
  // Role budgets of a declared role, or of any role in a locked tenant, change in the configuration repository.
  const locked = useTenantLocked();
  const fitsTable = useFitsTable();
  const [editing, setEditing] = useState<RoleEntry | null>(null);

  const reached = (r: RoleEntry) =>
    (callers ?? []).filter((p) => p.categories.some((c) => c.source === 'role' && c.id === r.role))
      .length;
  const reachedWords = (r: RoleEntry) => {
    if (callers === null) return 'Did not load';
    const n = reached(r);
    return n === 0 ? 'None seen' : `${n} ${n === 1 ? 'caller' : 'callers'}`;
  };

  // A reserved role cannot carry a budget: the bundle compiler skips it.
  const editable = (r: RoleEntry) =>
    canWrite && !r.reserved && !managedInGit(isDeclared(r), locked);
  const open = (r: RoleEntry) => {
    if (editable(r)) setEditing(r);
  };

  const editButton = (r: RoleEntry) =>
    r.reserved ? null : (
      <PermissionHint
        allowed={editable(r)}
        action={canWrite ? 'change a role managed in git' : 'change role budgets'}
      >
        <Button
          variant="outline"
          size="sm"
          responsiveSize="lg"
          disabled={!editable(r)}
          onClick={(e) => {
            e.stopPropagation();
            setEditing(r);
          }}
          aria-label={`Edit budget for ${r.role}`}
        >
          Edit
        </Button>
      </PermissionHint>
    );

  const columns: DataTableColumn<RoleEntry>[] = [
    {
      id: 'role',
      header: 'Role',
      gridWidth: 'minmax(0, 2fr)',
      minWidth: '14rem',
      locked: true,
      sortable: true,
      sortAccessor: (r) => r.role,
      cell: (r) => (
        <Stack direction="horizontal" align="center" gap="tight" minWidth="none">
          <Text size="supporting" weight="emphasis" mono truncate title={r.role}>
            {r.role}
          </Text>
          {r.reserved && (
            <Badge variant="secondary" size="sm">
              Cannot have a budget
            </Badge>
          )}
          {isDeclared(r) && <ManagedInGitBadge repository={r.repository} />}
        </Stack>
      ),
    },
    {
      id: 'budget',
      header: 'Budget',
      gridWidth: 'minmax(0, 1.5fr)',
      minWidth: '12rem',
      sortable: true,
      sortAccessor: (r) => r.budget?.limit_usd ?? 0,
      cell: (r) => (
        <Text size="supporting" color={r.budget ? 'foreground' : 'subtle'} tabular>
          {budgetWords(r)}
        </Text>
      ),
    },
    {
      id: 'callers',
      header: 'Callers this month',
      gridWidth: '10rem',
      minWidth: '10rem',
      sortable: true,
      sortAccessor: reached,
      cell: (r) => (
        <Text size="supporting" color="muted">
          {reachedWords(r)}
        </Text>
      ),
    },
    { id: 'actions', header: '', pinEnd: true, locked: true, gridWidth: '5rem', cell: editButton },
  ];

  const shared = {
    data: roles,
    getRowKey: (r: RoleEntry) => r.id,
    noun: 'roles',
    searchPlaceholder: 'Search roles…',
    searchFn: (r: RoleEntry, q: string) => r.role.toLowerCase().includes(q),
    emptyMessage: 'No roles yet. Add them under Policy, Roles.',
    filteredEmptyMessage: 'No roles match',
  };

  return (
    <>
      {fitsTable ? (
        <SmartTable
          {...shared}
          tableId="budgetRoles"
          columns={columns}
          defaultSortId="budget"
          defaultSortDir="desc"
          onRowClick={open}
          rowLabel={(r) => `Budget of ${r.role}`}
        />
      ) : (
        <RecordList
          {...shared}
          data={[...roles].sort((a, b) => (b.budget?.limit_usd ?? 0) - (a.budget?.limit_usd ?? 0))}
          renderItem={(r) => (
            <RecordCard
              title={r.role}
              mono
              subtitle={budgetWords(r)}
              trailing={editButton(r)}
              footer={
                <Stack direction="horizontal" align="center" gap="cozy" wrap>
                  <Text size="caption" color="muted">
                    {r.reserved ? 'Cannot have a budget' : `This month: ${reachedWords(r)}`}
                  </Text>
                  {isDeclared(r) && <ManagedInGitBadge repository={r.repository} />}
                </Stack>
              }
            />
          )}
        />
      )}

      {editing && (
        <BudgetEditModal
          key={editing.id}
          open
          kind="role"
          subject={editing.role}
          initialBudget={editing.budget}
          policyHref={APP_ROUTES.policy.roles}
          onClose={() => setEditing(null)}
          onSave={async (budget) => {
            const result = await updateRoleBudgetAction(editing.role, budget);
            if (result.ok) {
              setEditing(null);
              router.refresh();
              return { ok: true };
            }
            return { ok: false, message: result.message };
          }}
        />
      )}
    </>
  );
}
