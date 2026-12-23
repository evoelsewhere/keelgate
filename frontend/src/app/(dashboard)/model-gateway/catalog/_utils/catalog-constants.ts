import type { RoutingStrategy } from '../_types/catalog';

// ── Provider labels ───────────────────────────────────────────────────────────

const BASE_PROVIDER_LABELS: Record<string, string> = {
  bedrock: 'AWS Bedrock',
  vertexai: 'Vertex AI',
  azure: 'Azure OpenAI',
  compatible: 'Compatible endpoint',
};

// providerType returns the part of a provider name before ':'.
function providerType(provider: string): string {
  return provider.split(':', 1)[0];
}

// providerTypeTitle names the type alone ('AWS Bedrock'), nothing for a type without a name.
export function providerTypeTitle(provider: string): string | undefined {
  return BASE_PROVIDER_LABELS[providerType(provider)];
}

// providerLabel is the short label a name takes where the type is already
// shown: the InferenceProvider resource name ('bedrock:aus' shows 'aus').
export function providerLabel(provider: string): string {
  const type = providerType(provider);
  const name = provider.slice(type.length + 1);
  return name || BASE_PROVIDER_LABELS[type] || provider;
}

// providerTitle names the type and the resource ('AWS Bedrock: aus'). Badges,
// selects and filters show it, because a neutral badge carries no colour to
// tell the type by.
export function providerTitle(provider: string): string {
  const type = providerType(provider);
  const base = BASE_PROVIDER_LABELS[type];
  const name = provider.slice(type.length + 1);
  if (!base) return provider;
  return name ? `${base}: ${name}` : base;
}

// ── Strategy labels ───────────────────────────────────────────────────────────

export const STRATEGY_LABELS = {
  priority: 'Priority with failover',
  weighted: 'Weighted split',
  lowest_cost: 'Lowest cost',
} satisfies Record<RoutingStrategy, string>;
