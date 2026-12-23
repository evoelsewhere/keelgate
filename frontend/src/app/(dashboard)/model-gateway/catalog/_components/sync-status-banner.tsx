'use client';

/** @tier 3 — catalog-scoped. Promote to src/components/ if a second feature needs this. */

import { Stack, StatusDot, Text } from '@keelgate/hades';
import { useTimeZone } from '@keelgate/components';
import { fmtDate } from '@keelgate/utils';

export interface SyncSummary {
  lastSyncedAt: string | null; // RFC3339 or null if no pricing data
  modelsWithPricing: number;
  pricingFetchFailed: boolean;
  isStale: boolean; // computed server-side: last sync > 25 h ago
}

/**
 * One line about the price sync. A sync runs daily, so prices older than a day are out of date;
 * nothing says why, so the line says only that and how old they are.
 */
export function SyncStatusBanner({
  sync,
  priced,
  total,
}: {
  sync: SyncSummary;
  /** How many of the provider models have a price. */
  priced: number;
  total: number;
}) {
  const timeZone = useTimeZone();
  const [status, text] = ((): ['healthy' | 'degraded' | 'error', string] => {
    if (sync.pricingFetchFailed) return ['error', 'Prices did not load.'];
    if (!sync.lastSyncedAt || sync.modelsWithPricing === 0) {
      return ['degraded', 'No prices synced yet. They appear after the first daily sync.'];
    }
    const date = fmtDate(sync.lastSyncedAt, timeZone);
    if (sync.isStale) return ['degraded', `Prices are out of date. Last synced ${date}.`];
    return ['healthy', `Prices synced ${date}, ${priced} of ${total} models have a price`];
  })();

  return (
    <Stack direction="horizontal" align="start" gap="snug">
      {/* The dot stays with the first line when the words wrap. */}
      <Stack paddingTop="tight" shrink>
        <StatusDot status={status} size="sm" aria-hidden />
      </Stack>
      <Stack minWidth="none">
        <Text size="supporting" color="muted">
          {text}
        </Text>
      </Stack>
    </Stack>
  );
}
