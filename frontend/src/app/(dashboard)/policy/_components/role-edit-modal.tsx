'use client';

/**
 * @tier 3 — policy-scoped. Changes a role's scopes and budget. A save that names no budget keeps the
 * stored one, so removing a budget is its own call.
 */

import { useState } from 'react';
import {
  Alert,
  Button,
  Modal,
  ModalBody,
  ModalColumns,
  ModalFooter,
  ModalHeader,
  SectionLabel,
  Stack,
  Text,
} from '@keelgate/hades';
import {
  BudgetLimitFields,
  ScopePicker,
  budgetFromLimitValues,
  budgetLimitProblem,
  budgetLimitValuesFrom,
  budgetLimitsAnyOn,
  type ScopeOption,
} from '@keelgate/components';
import { updateRoleBudgetAction, upsertRoleAction } from '../_actions/roles';
import { useHasScope } from '../../_components/permissions-provider';
import type { BudgetAssignment, RoleEntry } from '../_types';
import { BUDGET_NEEDS } from '../_utils/grant-words';

/** Whether two budgets would be stored the same. */
const sameBudget = (a: BudgetAssignment, b: BudgetAssignment | null | undefined) =>
  a.limit_usd === b?.limit_usd &&
  a.reset_cadence === b?.reset_cadence &&
  Boolean(a.pooled) === Boolean(b?.pooled);

export function RoleEditModal({
  role,
  availableScopes,
  scopeOptions,
  scopesError,
  onClose,
  onSaved,
}: {
  role: RoleEntry;
  availableScopes: string[];
  scopeOptions?: ScopeOption[];
  /** Set when the scope vocabulary did not load: only the role's own scopes are listed. */
  scopesError: string | null;
  onClose: () => void;
  onSaved: () => void;
}) {
  const canBudget = useHasScope('platform:budgets:write');
  const [scopes, setScopes] = useState<string[]>([...(role.scopes ?? [])]);
  const [limits, setLimits] = useState(() => budgetLimitValuesFrom(role.budget));
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const asked = budgetLimitsAnyOn(limits, 'role');
  const problem = canBudget && asked ? budgetLimitProblem(limits, 'role') : null;

  async function save() {
    setSaving(true);
    setError(null);
    const next = canBudget && asked ? budgetFromLimitValues(limits, 'role') : null;
    const changed = next !== null && !sameBudget(next, role.budget);
    try {
      const saved = await upsertRoleAction({
        role: role.role,
        scopes,
        ...(changed && { budget: next }),
      });
      if (!saved.ok) {
        setError(saved.message);
        return;
      }
      if (canBudget && !asked && role.budget) {
        const cleared = await updateRoleBudgetAction(role.role, null);
        if (!cleared.ok) {
          setError(`The scopes were saved, but the budget was not removed: ${cleared.message}`);
          return;
        }
      }
      onSaved();
    } catch {
      setError('Could not save the role. Check your connection and try again.');
    } finally {
      setSaving(false);
    }
  }

  return (
    <Modal open onClose={saving ? () => undefined : onClose} size="wide">
      <ModalHeader title="Edit role" />
      <ModalBody constrained>
        <Stack gap="comfortable" minWidth="none">
          <Text size="supporting" mono style={{ overflowWrap: 'anywhere' }}>
            {role.role}
          </Text>

          <ModalColumns>
            <Stack gap="snug">
              <SectionLabel>Scopes</SectionLabel>
              {scopesError && (
                <Text size="supporting" color="muted">
                  {scopesError} Only the role&apos;s current scopes are listed.
                </Text>
              )}
              <ScopePicker
                options={scopesError ? undefined : scopeOptions}
                scopes={scopesError ? (role.scopes ?? []) : availableScopes}
                selected={scopes}
                onChange={setScopes}
              />
            </Stack>

            <Stack gap="snug">
              <SectionLabel>Budget</SectionLabel>
              {!canBudget && (
                <Text size="supporting" color="muted">
                  {BUDGET_NEEDS} You can still save the scopes.
                </Text>
              )}
              <BudgetLimitFields
                mode="role"
                values={limits}
                disabled={!canBudget}
                onChange={(patch) => setLimits((values) => ({ ...values, ...patch }))}
              />
            </Stack>
          </ModalColumns>

          {error && <Alert variant="error">{error}</Alert>}
        </Stack>
      </ModalBody>
      <ModalFooter>
        {(problem !== null || scopes.length === 0) && (
          <Stack grow minWidth="none">
            <Text size="caption" color="muted">
              {problem ?? 'Choose at least one scope.'}
            </Text>
          </Stack>
        )}
        <Button variant="outline" size="sm" responsiveSize="lg" onClick={onClose} disabled={saving}>
          Cancel
        </Button>
        <Button
          size="sm"
          responsiveSize="lg"
          onClick={() => void save()}
          disabled={saving || scopes.length === 0 || problem !== null}
        >
          {saving ? 'Saving…' : 'Save role'}
        </Button>
      </ModalFooter>
    </Modal>
  );
}
