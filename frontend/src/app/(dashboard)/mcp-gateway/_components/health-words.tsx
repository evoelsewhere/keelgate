/** @tier 3 — mcp-gateway-scoped. A server's health as a dot and a word. */
import { Stack, StatusDot, Text } from '@keelgate/hades';
import type { Health } from './server-words';

export function HealthWords({ health }: { health: Health }) {
  return (
    <Stack direction="horizontal" align="center" gap="snug" shrink>
      <StatusDot status={health.dot} size="sm" aria-hidden />
      <Text as="span" size="supporting">
        {health.label}
      </Text>
    </Stack>
  );
}
