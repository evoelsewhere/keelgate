/** @tier 3 — model-gateway-scoped. How model prices are written. */
import type { ModelObjectPricing } from '../_types';

/**
 * A price in USD: two decimals from $0.10, below that up to four significant digits, so that two
 * cheap models never read the same.
 */
export function formatPrice(usd: number): string {
  if (usd === 0 || usd >= 0.1) return `$${usd.toFixed(2)}`;
  const decimals = Math.min(10, 3 - Math.floor(Math.log10(usd)));
  // Trailing zeros go, but never below two decimals.
  return `$${usd.toFixed(decimals).replace(/(\.\d\d\d*?)0+$/, '$1')}`;
}

/** What a model that is not billed by tokens is billed by, where the catalog knows. */
export function nonTokenUnit(pricing: ModelObjectPricing): string {
  if ((pricing.image_input_cost ?? 0) > 0 || (pricing.image_output_cost ?? 0) > 0) {
    return 'By image';
  }
  if ((pricing.second_input_cost ?? 0) > 0 || (pricing.second_output_cost ?? 0) > 0) {
    return 'By second';
  }
  if ((pricing.request_input_cost ?? 0) > 0 || (pricing.request_output_cost ?? 0) > 0) {
    return 'By request';
  }
  return 'Not by tokens';
}

/** A model's price on one line, for a row without columns. */
export function priceLine(pricing: ModelObjectPricing | undefined): string {
  if (!pricing) return 'Unknown';
  if (pricing.non_token_only) return nonTokenUnit(pricing);
  return `${formatPrice(pricing.effective_input_cost_per_1m ?? 0)} in, ${formatPrice(
    pricing.effective_output_cost_per_1m ?? 0,
  )} out`;
}

/** Every price the catalog knows, one a line, each with its unit. */
export function priceLines(pricing: ModelObjectPricing | undefined): string[] {
  if (!pricing) return ['Unknown'];
  const tokens: [string, number | undefined][] = pricing.non_token_only
    ? []
    : [
        ['in per 1M tokens', pricing.effective_input_cost_per_1m ?? 0],
        ['out per 1M tokens', pricing.effective_output_cost_per_1m ?? 0],
      ];
  const others: [string, number | undefined][] = [
    ['cache read per 1M tokens', pricing.cache_read_cost_per_1m],
    ['cache write per 1M tokens', pricing.cache_write_cost_per_1m],
    ['per image in', pricing.image_input_cost],
    ['per image out', pricing.image_output_cost],
    ['per request in', pricing.request_input_cost],
    ['per request out', pricing.request_output_cost],
    ['per second in', pricing.second_input_cost],
    ['per second out', pricing.second_output_cost],
    ['per 1M audio tokens in', pricing.audio_input_cost_per_1m],
    ['per 1M audio tokens out', pricing.audio_output_cost_per_1m],
  ];
  const lines = [...tokens, ...others.filter(([, usd]) => (usd ?? 0) > 0)].map(
    ([unit, usd]) => `${formatPrice(usd ?? 0)} ${unit}`,
  );
  return lines.length > 0 ? lines : [nonTokenUnit(pricing)];
}
