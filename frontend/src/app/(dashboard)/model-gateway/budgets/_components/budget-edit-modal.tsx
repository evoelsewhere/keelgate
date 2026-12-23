/** @tier 3 — budgets-page-scoped. Promote to src/components/ if a second feature needs this. */
'use client';

import { useCallback, useState } from 'react';
import Link from 'next/link';
import {
  Alert,
  Anchor,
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
} from '@keelgate/components';
import type { BudgetAssignment } from '../../../policy/_types/api';

interface BudgetEditModalProps {
  open: boolean;
  /** "role" budgets carry a pooled toggle; "grant" budgets carry a per-run limit. */
  kind: 'role' | 'grant';
  /** Display name of the role or grant principal being edited. */
  subject: string;
  initialBudget: BudgetAssignment | null | undefined;
  /** Where the role or grant is edited in full. */
  policyHref?: string;
  onClose: () => void;
  /** Persist the new budget; null removes the assignment. */
  onSave: (
    budget: BudgetAssignment | null,
  ) => Promise<{ ok: true } | { ok: false; message: string }>;
}

export function BudgetEditModal({
  open,
  kind,
  subject,
  initialBudget,
  policyHref,
  onClose,
  onSave,
}: BudgetEditModalProps) {
  const [limits, setLimits] = useState(() => budgetLimitValuesFrom(initialBudget));
  const [submitting, setSubmitting] = useState(false);
  const [submitError, setSubmitError] = useState<string | null>(null);

  const problem = budgetLimitProblem(limits, kind);
  const valid = problem === null;

  const submit = useCallback(
    async (budget: BudgetAssignment | null) => {
      setSubmitting(true);
      setSubmitError(null);
      const result = await onSave(budget);
      if (!result.ok) {
        setSubmitError(result.message);
      }
      setSubmitting(false);
    },
    [onSave],
  );

  // Saving always keeps the other row's value, so editing one limit never drops the other.
  const buildBudget = (): BudgetAssignment => budgetFromLimitValues(limits, kind)!;

  return (
    <Modal open={open} onClose={onClose} size="xl">
      <ModalHeader title={`${initialBudget ? 'Edit' : 'Set'} the budget of ${subject}`} />
      <ModalBody flushY>
        <Stack gap="comfortable">
          <BudgetLimitFields
            mode={kind}
            values={limits}
            onChange={(patch) => setLimits((v) => ({ ...v, ...patch }))}
          />

          <Text size="supporting" color="subtle">
            Requests stop when spend reaches any limit that applies. A week starts on Monday at
            00:00 UTC, a month on the 1st.
          </Text>

          {problem && (
            <Text size="supporting" color="muted">
              {problem}
            </Text>
          )}

          {submitError && <Alert variant="error">{submitError}</Alert>}

          {policyHref && (
            <Anchor asChild>
              <Link href={policyHref}>Open in Policy</Link>
            </Anchor>
          )}
        </Stack>
      </ModalBody>
      <ModalFooter>
        {initialBudget && (
          <Button
            variant="outline"
            size="sm"
            responsiveSize="lg"
            onClick={() => void submit(null)}
            disabled={submitting}
          >
            Remove
          </Button>
        )}
        <Button
          variant="outline"
          size="sm"
          responsiveSize="lg"
          onClick={onClose}
          disabled={submitting}
        >
          Cancel
        </Button>
        <Button
          size="sm"
          responsiveSize="lg"
          onClick={() => void submit(buildBudget())}
          disabled={submitting || !valid}
        >
          {submitting ? 'Saving…' : 'Save'}
        </Button>
      </ModalFooter>
    </Modal>
  );
}
