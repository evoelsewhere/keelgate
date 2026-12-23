/** @tier 3 — model-gateway-scoped. The price cell of the model tables. */
import { Badge, Stack, Text } from '@keelgate/hades';
import type { ModelObjectPricing } from '../_types';
import { formatPrice, nonTokenUnit } from './price-format';

function Amount({ usd, side }: { usd: number; side: 'in' | 'out' }) {
  return (
    <Stack direction="horizontal" align="baseline" justify="end" gap="tight" grow>
      <Text as="span" size="supporting" mono tabular>
        {formatPrice(usd)}
      </Text>
      <Text as="span" size="caption" color="subtle">
        {side}
      </Text>
    </Stack>
  );
}

/**
 * Input then output price per 1M tokens, right-aligned so that a column of them compares. The unit
 * is named once, in the column header.
 */
export function PriceCell({
  pricing,
  override = false,
}: {
  pricing: ModelObjectPricing | undefined;
  /** The price was set here, in place of the synced one. */
  override?: boolean;
}) {
  if (!pricing || pricing.non_token_only) {
    return (
      <Text as="span" size="supporting" color="subtle" align="end">
        {pricing ? nonTokenUnit(pricing) : 'Unknown'}
      </Text>
    );
  }
  return (
    <Stack gap="none" align="end">
      <Stack direction="horizontal" gap="snug">
        <Amount usd={pricing.effective_input_cost_per_1m ?? 0} side="in" />
        <Amount usd={pricing.effective_output_cost_per_1m ?? 0} side="out" />
      </Stack>
      {override && (
        <Badge variant="outline" size="sm">
          Set by admin
        </Badge>
      )}
    </Stack>
  );
}
