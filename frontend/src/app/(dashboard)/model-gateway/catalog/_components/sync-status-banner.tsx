'use client';

/** @tier 3 — catalog-scoped. Promote to src/components/ if a second feature needs this. */

import { Badge, Stack, StatusDot, Text } from '@keelgate/hades';
import { useTimeZone } from '@keelgate/components';
import { fmtDate } from '@keelgate/utils';

export interface SyncSummary {
  lastSyncedAt: string | null; // RFC3339 or null if no pricing data
  modelsWithPricing: number;
  pricingFetchFailed: boolean;
  isStale: boolean; // computed server-side: last sync > 25 h ago
}

interface SyncStatusBannerProps {
  sync: SyncSummary;
}

/** One quiet line about the pricing sync: a status dot, what is true, and how many models it covers. */
function SyncLine({
  status,
  children,
  models,
}: {
  status: 'healthy' | 'degraded';
  children: string;
  models?: number;
}) {
  return (
    <Stack direction="horizontal" align="center" gap="snug" wrap>
      <StatusDot status={status} size="sm" aria-hidden />
      <Text size="caption" color="muted">
        {children}
      </Text>
      {models !== undefined ? (
        <Badge variant="outline" size="sm">
          {models} model{models !== 1 ? 's' : ''} with pricing
        </Badge>
      ) : null}
    </Stack>
  );
}

export function SyncStatusBanner({ sync }: SyncStatusBannerProps) {
  const timeZone = useTimeZone();
  if (sync.pricingFetchFailed) {
    return (
      <SyncLine status="degraded">
        Pricing data unavailable. Effective prices cannot be displayed.
      </SyncLine>
    );
  }

  if (!sync.lastSyncedAt || sync.modelsWithPricing === 0) {
    return (
      <SyncLine status="degraded">
        No pricing data synced yet. Prices will appear after the first scheduled sync.
      </SyncLine>
    );
  }

  if (sync.isStale) {
    return (
      <SyncLine status="degraded" models={sync.modelsWithPricing}>
        {`Pricing data may be stale. Last synced ${fmtDate(sync.lastSyncedAt, timeZone)}`}
      </SyncLine>
    );
  }

  return (
    <SyncLine status="healthy" models={sync.modelsWithPricing}>
      {`Pricing in sync. Last synced ${fmtDate(sync.lastSyncedAt, timeZone)}`}
    </SyncLine>
  );
}
