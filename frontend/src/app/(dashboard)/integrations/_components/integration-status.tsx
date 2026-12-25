/** @tier 3 — integrations-scoped. Whether an integration works, in words. */
import { Stack, StatusDot, Text } from '@keelgate/hades';
import type { Integration, IntegrationFault } from '@keelgate/shared/api';
import { faultVariant } from '../_types';

const FAULT_WORDS: Record<IntegrationFault['kind'], string> = {
  needs_setup: 'Needs setup',
  out_of_sync: 'Out of sync',
  failing: 'Failing',
  expiring: 'Expires soon',
  invalid_manifest: 'Refused',
};

export function statusOf({ fault, state }: Integration): {
  label: string;
  dot: 'healthy' | 'degraded' | 'error' | 'pending';
} {
  // Not yet running is a step on the way, not something to act on.
  if (fault === undefined && state === 'connecting') return { label: 'Connecting', dot: 'pending' };
  if (fault === undefined) return { label: 'Working', dot: 'healthy' };
  return {
    label: FAULT_WORDS[fault.kind],
    dot: faultVariant(fault) === 'error' ? 'error' : 'degraded',
  };
}

export function IntegrationStatus({ integration }: { integration: Integration }) {
  const { label, dot } = statusOf(integration);
  return (
    <Stack direction="horizontal" align="center" gap="snug" shrink>
      <StatusDot status={dot} size="sm" aria-hidden />
      <Text as="span" size="supporting">
        {label}
      </Text>
    </Stack>
  );
}
