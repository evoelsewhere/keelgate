/** A pricing catalog entry in the shape the price cell and lines read. */
import type { ModelObjectPricing } from '../../_types';
import type { PricingEntry } from '../_types/catalog';

export function hasTokenPricing(pricing: PricingEntry): boolean {
  return pricing.effective_input_cost_per_1m > 0 || pricing.effective_output_cost_per_1m > 0;
}

export function hasNonTokenPricing(pricing: PricingEntry): boolean {
  return (
    (pricing.synced_image_input_cost_per_image ?? 0) > 0 ||
    (pricing.synced_image_output_cost_per_image ?? 0) > 0 ||
    (pricing.synced_request_input_cost ?? 0) > 0 ||
    (pricing.synced_request_output_cost ?? 0) > 0 ||
    (pricing.synced_second_input_cost ?? 0) > 0 ||
    (pricing.synced_second_output_cost ?? 0) > 0 ||
    (pricing.synced_audio_input_cost_per_1m ?? 0) > 0 ||
    (pricing.synced_audio_output_cost_per_1m ?? 0) > 0
  );
}

const units = (pricing: PricingEntry) => ({
  image_input_cost: pricing.synced_image_input_cost_per_image,
  image_output_cost: pricing.synced_image_output_cost_per_image,
  request_input_cost: pricing.synced_request_input_cost,
  request_output_cost: pricing.synced_request_output_cost,
  second_input_cost: pricing.synced_second_input_cost,
  second_output_cost: pricing.synced_second_output_cost,
});

/** What a caller pays: the effective token prices. */
export function cellPricing(pricing: PricingEntry | undefined): ModelObjectPricing | undefined {
  if (!pricing) return undefined;
  return {
    effective_input_cost_per_1m: pricing.effective_input_cost_per_1m,
    effective_output_cost_per_1m: pricing.effective_output_cost_per_1m,
    non_token_only: !hasTokenPricing(pricing) && hasNonTokenPricing(pricing),
    ...units(pricing),
  };
}

/** What the sync brought in, before any price set here. */
export function syncedPricing(pricing: PricingEntry): ModelObjectPricing {
  return {
    effective_input_cost_per_1m: pricing.synced_input_cost_per_1m,
    effective_output_cost_per_1m: pricing.synced_output_cost_per_1m,
    cache_read_cost_per_1m: pricing.synced_cache_read_cost_per_1m ?? undefined,
    cache_write_cost_per_1m: pricing.synced_cache_write_cost_per_1m ?? undefined,
    audio_input_cost_per_1m: pricing.synced_audio_input_cost_per_1m,
    audio_output_cost_per_1m: pricing.synced_audio_output_cost_per_1m,
    non_token_only: !hasTokenPricing(pricing) && hasNonTokenPricing(pricing),
    ...units(pricing),
  };
}

/** A price after an admin set these token prices. Null is none, so the synced one applies. */
export function withOwnPrices(
  pricing: PricingEntry,
  input: number | null,
  output: number | null,
): PricingEntry {
  return {
    ...pricing,
    override_input_cost_per_1m: input,
    override_output_cost_per_1m: output,
    effective_input_cost_per_1m: input ?? pricing.synced_input_cost_per_1m,
    effective_output_cost_per_1m: output ?? pricing.synced_output_cost_per_1m,
    has_override: [
      input,
      output,
      pricing.override_cache_read_cost_per_1m,
      pricing.override_cache_write_cost_per_1m,
    ].some((price) => price != null),
  };
}
