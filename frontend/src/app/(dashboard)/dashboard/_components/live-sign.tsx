'use client';

/**
 * @tier 3 · dashboard-scoped. Says that the page keeps itself current and how old its figures are.
 * It is no live region: a screen reader would be told of every refresh.
 */

import { useEffect, useState } from 'react';
import { Stack, StatusDot, Text } from '@keelgate/hades';
import { useNow } from '@keelgate/components';
import { useFreshness } from '../_hooks/use-resource';

/** "12 s", "3 min", "2 h" */
export function ageWords(ms: number): string {
  const s = Math.max(0, Math.round(ms / 1000));
  if (s < 90) return `${s} s`;
  const m = Math.round(s / 60);
  return m < 90 ? `${m} min` : `${Math.round(m / 60)} h`;
}

export function LiveSign() {
  const { readAt, failing } = useFreshness();
  const [, tick] = useState(0);
  useEffect(() => {
    const timer = window.setInterval(() => {
      if (document.visibilityState === 'visible') tick((n) => n + 1);
    }, 1_000);
    return () => window.clearInterval(timer);
  }, []);
  const now = useNow();
  const age = readAt === null ? null : `updated ${ageWords(now - readAt)} ago`;
  return (
    <Stack
      direction="horizontal"
      align="center"
      gap="snug"
      title="Figures over 30 and 90 days are read every 5 minutes, the others every 30 seconds"
    >
      <StatusDot status={failing ? 'degraded' : age === null ? 'idle' : 'healthy'} size="sm" />
      <Text as="span" size="caption" color="muted" tabular style={{ whiteSpace: 'nowrap' }}>
        {failing ? 'Not updating' : 'Live'}
        {age !== null && `, ${age}`}
      </Text>
    </Stack>
  );
}
