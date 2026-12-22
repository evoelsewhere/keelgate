/** @tier 3 — budgets-page-scoped. A budget's state as a dot and a word. */
import { Stack, StatusDot, Text } from '@keelgate/hades';
import { STATE_WORDS, type BudgetState } from './budget-principal-format';

export function StateWords({ state }: { state: BudgetState }) {
  const { label, dot } = STATE_WORDS[state];
  return (
    <Stack direction="horizontal" align="center" gap="snug" shrink>
      <StatusDot status={dot} size="sm" aria-hidden />
      <Text as="span" size="supporting">
        {label}
      </Text>
    </Stack>
  );
}
