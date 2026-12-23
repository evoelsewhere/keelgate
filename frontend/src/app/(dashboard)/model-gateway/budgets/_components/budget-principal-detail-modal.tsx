/** @tier 3 — budgets-page-scoped. One caller: what they spent, what limits them and who they are. */
'use client';

import { FactList, Modal, ModalBody, ModalHeader, Stack, Text } from '@keelgate/hades';
import type { Fact } from '@keelgate/hades';
import { principalLabel, useTimeZone } from '@keelgate/components';
import { fmtDate, fmtUsd } from '@keelgate/utils';
import type { BudgetPrincipalRow } from '../../_types';
import { principalDisplay } from './principal-display';
import {
  budgetState,
  limitWords,
  sourceDetail,
  sourceName,
  STATE_WORDS,
  utilisation,
} from './budget-principal-format';

function Group({ title, facts }: { title: string; facts: Fact[] }) {
  return (
    <Stack gap="snug">
      <Text size="supporting" weight="strong">
        {title}
      </Text>
      <FactList facts={facts} />
    </Stack>
  );
}

interface BudgetPrincipalDetailModalProps {
  principal: BudgetPrincipalRow | null;
  onClose: () => void;
}

export function BudgetPrincipalDetailModal({
  principal,
  onClose,
}: BudgetPrincipalDetailModalProps) {
  const timeZone = useTimeZone();
  if (!principal) return null;
  const name = principalDisplay(
    principal.principal_id,
    principal.principal_type,
    principal,
  ).primary;
  const state = STATE_WORDS[budgetState(principal)].label;

  return (
    <Modal open onClose={onClose} size="lg">
      <ModalHeader
        title={name}
        description={
          principal.principal_type ? `${principalLabel(principal.principal_type)}, ${state}` : state
        }
      />
      <ModalBody>
        <Stack gap="spacious">
          <Group
            title="Spend"
            facts={[
              ...(principal.has_limit
                ? [
                    {
                      label: 'Limit',
                      value: limitWords(
                        principal.effective_limit_usd,
                        principal.effective_reset_cadence,
                      ),
                    },
                    { label: 'Spent', value: fmtUsd(principal.effective_spend_usd) },
                    { label: 'Share used', value: `${Math.round(utilisation(principal) * 100)}%` },
                  ]
                : [{ label: 'Limit', value: 'No limit' }]),
              { label: 'Spent this month', value: fmtUsd(principal.current_spend_usd) },
              {
                label: 'Last active',
                value: principal.last_active_at
                  ? fmtDate(principal.last_active_at, timeZone)
                  : 'Never',
              },
            ]}
          />
          {principal.categories.length > 0 && (
            <Group
              title="Comes from"
              facts={principal.categories.map((cat) => ({
                label: sourceName(cat, name),
                value: sourceDetail(cat) || 'No limit of its own',
                ...(cat.source === 'grant' && { copy: cat.id }),
              }))}
            />
          )}
          <Group
            title="Caller"
            facts={[
              {
                label: 'Caller id',
                value: principal.principal_id,
                mono: true,
                copy: principal.principal_id,
              },
              ...(principal.email ? [{ label: 'Email', value: principal.email }] : []),
              ...(principal.display_name ? [{ label: 'Name', value: principal.display_name }] : []),
            ]}
          />
        </Stack>
      </ModalBody>
    </Modal>
  );
}
