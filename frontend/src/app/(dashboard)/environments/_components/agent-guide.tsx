'use client';

/** @tier 3 — environments-scoped. The text an agent is told, in a box that scrolls on its own. */

import { Stack, Text } from '@keelgate/hades';

export function AgentGuide({ text }: { text: string }) {
  return (
    <Stack
      role="region"
      aria-label="What the agent is told"
      tabIndex={0}
      overflowY="auto"
      padding="cozy"
      style={{
        maxHeight: '18rem',
        borderRadius: 'var(--radius-md)',
        background: 'var(--color-surface-elevated)',
      }}
    >
      <Text
        size="micro"
        mono
        color="muted"
        style={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}
      >
        {text}
      </Text>
    </Stack>
  );
}
