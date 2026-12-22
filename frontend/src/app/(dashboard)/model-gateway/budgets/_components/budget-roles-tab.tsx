/** @tier 3 — budgets-page-scoped. Promote to src/components/ if a second feature needs this. */
'use client';

import { useMemo, useState } from 'react';
import { useRouter } from 'next/navigation';
import { Badge, Button, DataTable, EmptyState, Icon, Stack, Text } from '@keelgate/hades';
import type { DataTableColumn } from '@keelgate/hades';
import { useHasScope, useTenantLocked } from '../../../_components/permissions-provider';
import { isDeclared, managedInGit } from '@keelgate/lib/declarative';
import { fmtUsd, fmtWindowSuffix } from '@keelgate/utils';
import { updateRoleBudgetAction } from '../../../policy/_actions/roles';
import type { RoleEntry } from '../../../policy/_types/api';
import { BudgetEditModal } from './budget-edit-modal';
import {
  ManagedInGitBadge,
  PermissionHint,
  RecordCard,
  RecordCardList,
  useIsDesktop,
} from '@keelgate/components';
import { StatusNotice } from '../../_components/analytics/status-notice';
import { TabIntro } from './tab-intro';

/** A reserved role cannot carry a budget, and a declared or locked one changes in the repository. */
function canEditRole(r: RoleEntry, locked: boolean): boolean {
  return !r.reserved && !managedInGit(isDeclared(r), locked);
}

interface BudgetRolesTabProps {
  roles: RoleEntry[];
}

export function BudgetRolesTab({ roles }: BudgetRolesTabProps) {
  const router = useRouter();
  const canWrite = useHasScope('platform:budgets:write');
  // Role budgets of a declared role, or of any role in a locked tenant, change in the configuration repository.
  const locked = useTenantLocked();
  const isDesktop = useIsDesktop();
  const [editing, setEditing] = useState<RoleEntry | null>(null);

  const columns = useMemo<DataTableColumn<RoleEntry>[]>(
    () => [
      {
        id: 'role',
        header: 'Role',
        gridWidth: 'minmax(0, 2fr)',
        minWidth: '12rem',
        locked: true,
        sortable: true,
        sortAccessor: (r) => r.role,
        cell: (r) => (
          <Stack direction="horizontal" align="center" gap="tight">
            <Text size="caption" mono weight="emphasis">
              {r.role}
            </Text>
            {r.reserved && (
              <Badge variant="secondary" size="sm">
                not budgetable
              </Badge>
            )}
            {isDeclared(r) && <ManagedInGitBadge repository={r.repository} />}
          </Stack>
        ),
      },
      {
        id: 'budget',
        header: 'Budget',
        gridWidth: '10rem',
        minWidth: '7rem',
        sortable: true,
        sortAccessor: (r) => r.budget?.limit_usd ?? 0,
        cell: (r) =>
          r.budget ? (
            <Stack direction="horizontal" align="center" gap="tight">
              <Text size="caption" mono>
                {fmtUsd(r.budget.limit_usd ?? 0)}
                {fmtWindowSuffix(r.budget.reset_cadence)}
              </Text>
              {r.budget.pooled && (
                <Badge variant="elevated" size="sm">
                  pool
                </Badge>
              )}
            </Stack>
          ) : (
            <Text size="caption" color="subtle">
              —
            </Text>
          ),
      },
      {
        id: 'scopes',
        header: 'Scopes',
        gridWidth: '6rem',
        minWidth: '4.5rem',
        cell: (r) => (
          <Text size="caption" color="subtle">
            {(r.scopes ?? []).length}
          </Text>
        ),
      },
      {
        id: 'actions',
        header: '',
        pinEnd: true,
        locked: true,
        gridWidth: '4rem',
        cell: (r) => {
          // Reserved roles cannot carry budgets: the bundle compiler skips them.
          if (!canEditRole(r, locked)) return null;
          return (
            <PermissionHint allowed={canWrite} action="change role budgets">
              <Button
                variant="ghost"
                size="icon-sm"
                disabled={!canWrite}
                onClick={(e) => {
                  e.stopPropagation();
                  setEditing(r);
                }}
                aria-label={`Edit budget for ${r.role}`}
              >
                <Icon name="edit" size="2xs" />
              </Button>
            </PermissionHint>
          );
        },
      },
    ],
    [canWrite, locked],
  );

  const budgetText = (r: RoleEntry) =>
    r.budget ? `${fmtUsd(r.budget.limit_usd ?? 0)}${fmtWindowSuffix(r.budget.reset_cadence)}` : '—';

  return (
    <Stack gap="comfortable">
      <TabIntro
        title="Role Budgets"
        description="Weekly or monthly limits carried by OIDC roles: per-member allowances or shared pools."
      />

      <StatusNotice tone="info">
        <Text size="supporting" color="muted">
          A role budget applies to all principals the IDP asserts the role for at login. Editing
          here preserves the role&apos;s scope mappings. Manage scopes on the Policy → Roles page.
        </Text>
      </StatusNotice>

      {isDesktop ? (
        <DataTable
          data={roles}
          columns={columns}
          getRowKey={(r) => r.id}
          noun="roles"
          searchPlaceholder="Search roles…"
          searchFn={(r, q) => r.role.toLowerCase().includes(q)}
          defaultSortId="budget"
          defaultSortDir="desc"
          emptyMessage="No roles configured. Create roles on the Policy → Roles page."
          filteredEmptyMessage="No roles match your search."
        />
      ) : roles.length === 0 ? (
        <EmptyState
          icon="shield"
          title="No roles configured"
          description="Create roles on the Policy → Roles page."
        />
      ) : (
        <RecordCardList>
          {[...roles]
            .sort((a, b) => (b.budget?.limit_usd ?? 0) - (a.budget?.limit_usd ?? 0))
            .map((r) => (
              <RecordCard
                key={r.id}
                title={r.role}
                mono
                subtitle={r.reserved ? 'Not budgetable' : undefined}
                trailing={
                  <Stack direction="horizontal" align="center" gap="tight">
                    <Text size="supporting" weight="emphasis" mono tabular>
                      {budgetText(r)}
                    </Text>
                    {r.budget?.pooled && (
                      <Badge variant="elevated" size="sm">
                        pool
                      </Badge>
                    )}
                  </Stack>
                }
                fields={[{ label: 'Scopes', value: String((r.scopes ?? []).length) }]}
                footer={
                  isDeclared(r) || canEditRole(r, locked) ? (
                    <Stack direction="horizontal" align="center" justify="between" gap="snug" wrap>
                      {isDeclared(r) ? <ManagedInGitBadge repository={r.repository} /> : <Stack />}
                      {canEditRole(r, locked) && (
                        <PermissionHint allowed={canWrite} action="change role budgets">
                          <Button
                            variant="outline"
                            size="sm"
                            responsiveSize="lg"
                            disabled={!canWrite}
                            onClick={() => setEditing(r)}
                            aria-label={`Edit budget for ${r.role}`}
                          >
                            <Icon name="edit" size="2xs" />
                            Edit budget
                          </Button>
                        </PermissionHint>
                      )}
                    </Stack>
                  ) : undefined
                }
              />
            ))}
        </RecordCardList>
      )}

      {editing && (
        <BudgetEditModal
          key={editing.id}
          open
          kind="role"
          subject={editing.role}
          initialBudget={editing.budget}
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
    </Stack>
  );
}
