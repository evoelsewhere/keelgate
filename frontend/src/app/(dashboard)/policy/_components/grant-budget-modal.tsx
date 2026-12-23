'use client';

/**
 * @tier 3 — policy-scoped. Changes the budget of a person's grant, the one thing about a grant that
 * can be changed. The write replaces the whole budget, and one that names none removes it.
 */

import { useState } from 'react';
import {
  Alert,
  Button,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  Stack,
  Text,
} from '@keelgate/hades';
import {
  BudgetLimitFields,
  budgetFromLimitValues,
  budgetLimitProblem,
  budgetLimitValuesFrom,
  budgetLimitsAnyOn,
} from '@keelgate/components';
import { updateGrantBudgetAction } from '../_actions/grants';
import type { Grant } from '../_types';

export function GrantBudgetModal({
  grant,
  name,
  onClose,
  onSaved,
}: {
  grant: Grant;
  name: string;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [limits, setLimits] = useState(() => budgetLimitValuesFrom(grant.budget));
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const asked = budgetLimitsAnyOn(limits, 'grant');
  const problem = asked ? budgetLimitProblem(limits, 'grant') : null;

  async function save() {
    setSaving(true);
    setError(null);
    try {
      const result = await updateGrantBudgetAction(
        grant.id,
        asked ? budgetFromLimitValues(limits, 'grant') : null,
      );
      if (result.ok) onSaved();
      else setError(result.message);
    } catch {
      setError('Could not save the budget. Check your connection and try again.');
    } finally {
      setSaving(false);
    }
  }

  return (
    <Modal open onClose={saving ? () => undefined : onClose} size="lg">
      <ModalHeader title={name} description="Budget" />
      <ModalBody constrained>
        <Stack gap="comfortable" minWidth="none">
          <Text size="supporting" color="muted">
            With no limit on, the grant has no budget.
          </Text>
          <BudgetLimitFields
            mode="grant"
            values={limits}
            onChange={(patch) => setLimits((values) => ({ ...values, ...patch }))}
          />
          {error && <Alert variant="error">{error}</Alert>}
        </Stack>
      </ModalBody>
      <ModalFooter>
        {problem !== null && (
          <Stack grow minWidth="none">
            <Text size="caption" color="muted">
              {problem}
            </Text>
          </Stack>
        )}
        <Button variant="outline" size="sm" responsiveSize="lg" onClick={onClose} disabled={saving}>
          Cancel
        </Button>
        <Button
          size="sm"
          responsiveSize="lg"
          disabled={saving || problem !== null}
          onClick={() => void save()}
        >
          {saving ? 'Saving…' : 'Save budget'}
        </Button>
      </ModalFooter>
    </Modal>
  );
}
