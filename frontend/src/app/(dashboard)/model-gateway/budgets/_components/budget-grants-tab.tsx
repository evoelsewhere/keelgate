/** @tier 3 — budgets-page-scoped. The budget each grant gives the one who holds it. */
'use client';

import { useState } from 'react';
import { useRouter } from 'next/navigation';
import { Button, Stack, Text } from '@keelgate/hades';
import {
  PermissionHint,
  RecordCard,
  RecordList,
  SmartTable,
  principalLabel,
  useFitsTable,
} from '@keelgate/components';
import type { DataTableColumn } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { useHasScope } from '../../../_components/permissions-provider';
import { updateGrantBudgetAction } from '../../../policy/_actions/grants';
import { GrantOwnerLink } from '../../../policy/_components/grant-owner-link';
import { isGrantEditable } from '../../../policy/_utils/grant-owner';
import type { Grant } from '../../../policy/_types/api';
import type { PrincipalIdentity } from '../../_types';
import { BudgetEditModal } from './budget-edit-modal';
import { principalDisplay } from './principal-display';
import { limitWords, money } from './budget-principal-format';

/** The window limit and the per-run limit, whichever are set. */
function budgetWords(g: Grant): string {
  const parts = [
    g.budget?.limit_usd ? limitWords(g.budget.limit_usd, g.budget.reset_cadence) : null,
    g.budget?.per_run_limit_usd ? `${money(g.budget.per_run_limit_usd)} a run` : null,
  ].filter(Boolean);
  return parts.length > 0 ? parts.join(', ') : 'No budget';
}

interface BudgetGrantsTabProps {
  grants: Grant[];
  identities: Record<string, PrincipalIdentity>;
}

export function BudgetGrantsTab({ grants, identities }: BudgetGrantsTabProps) {
  const router = useRouter();
  const canWrite = useHasScope('platform:budgets:write');
  const fitsTable = useFitsTable();
  const [editing, setEditing] = useState<Grant | null>(null);

  const nameOf = (g: Grant) =>
    principalDisplay(g.principal_id, g.principal_type, identities[g.principal_id]).primary;

  // Only a person's grant takes a budget here; the agent, trigger or key that owns any other
  // grant sets its own.
  const open = (g: Grant) => {
    if (canWrite && isGrantEditable(g)) setEditing(g);
  };
  const editButton = (g: Grant) =>
    isGrantEditable(g) ? (
      <PermissionHint allowed={canWrite} action="change grant budgets">
        <Button
          variant="outline"
          size="sm"
          responsiveSize="lg"
          disabled={!canWrite}
          onClick={(e) => {
            e.stopPropagation();
            setEditing(g);
          }}
          aria-label={`Edit budget for ${g.principal_id}`}
        >
          Edit
        </Button>
      </PermissionHint>
    ) : (
      <GrantOwnerLink grant={g} />
    );

  const columns: DataTableColumn<Grant>[] = [
    {
      id: 'caller',
      header: 'Caller',
      gridWidth: 'minmax(0, 2fr)',
      minWidth: '14rem',
      locked: true,
      sortable: true,
      sortAccessor: nameOf,
      cell: (g) => (
        <Stack gap="none" minWidth="none">
          <Text size="supporting" weight="emphasis" truncate title={g.principal_id}>
            {nameOf(g)}
          </Text>
          <Text size="caption" color="subtle">
            {principalLabel(g.principal_type)}
          </Text>
        </Stack>
      ),
    },
    {
      id: 'budget',
      header: 'Budget',
      gridWidth: 'minmax(0, 1.5fr)',
      minWidth: '14rem',
      sortable: true,
      sortAccessor: (g) => g.budget?.limit_usd ?? 0,
      cell: (g) => (
        <Text size="supporting" color={g.budget ? 'foreground' : 'subtle'} tabular>
          {budgetWords(g)}
        </Text>
      ),
    },
    { id: 'actions', header: '', pinEnd: true, locked: true, gridWidth: '8rem', cell: editButton },
  ];

  const shared = {
    data: grants,
    getRowKey: (g: Grant) => g.id,
    noun: 'grants',
    searchPlaceholder: 'Search callers…',
    searchFn: (g: Grant, q: string) =>
      [g.principal_id, nameOf(g), principalLabel(g.principal_type)].some((v) =>
        v.toLowerCase().includes(q),
      ),
    emptyMessage: 'No grants yet. Add them under Policy, Grants.',
    filteredEmptyMessage: 'No grants match',
  };

  return (
    <>
      {fitsTable ? (
        <SmartTable
          {...shared}
          tableId="budgetGrants"
          columns={columns}
          defaultSortId="budget"
          defaultSortDir="desc"
          onRowClick={open}
          rowLabel={(g) => `Budget of ${nameOf(g)}`}
        />
      ) : (
        <RecordList
          {...shared}
          data={[...grants].sort((a, b) => (b.budget?.limit_usd ?? 0) - (a.budget?.limit_usd ?? 0))}
          renderItem={(g) => (
            <RecordCard
              title={nameOf(g)}
              subtitle={budgetWords(g)}
              trailing={editButton(g)}
              footer={
                <Text size="caption" color="muted">
                  {principalLabel(g.principal_type)}
                </Text>
              }
            />
          )}
        />
      )}

      {editing && (
        <BudgetEditModal
          key={editing.id}
          open
          kind="grant"
          subject={nameOf(editing)}
          initialBudget={editing.budget}
          policyHref={APP_ROUTES.policy.grants}
          onClose={() => setEditing(null)}
          onSave={async (budget) => {
            const result = await updateGrantBudgetAction(editing.id, budget);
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
