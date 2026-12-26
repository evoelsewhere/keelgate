/** @tier 3: factories-scoped. How a factory is doing, as a dot and a few words. */
import { Stack, StatusDot, Text } from '@keelgate/hades';
import type { StateWords } from '../_lib/factory-words';

const COLOR = {
  healthy: 'status-healthy',
  degraded: 'status-degraded',
  error: 'status-error',
  pending: 'muted',
  idle: 'muted',
} as const;

export function FactoryState({ text, tone }: StateWords) {
  return (
    <Stack direction="horizontal" align="center" gap="tight" role="status">
      <StatusDot status={tone} size="sm" aria-hidden />
      <Text as="span" size="supporting" color={COLOR[tone]}>
        {text}
      </Text>
    </Stack>
  );
}
