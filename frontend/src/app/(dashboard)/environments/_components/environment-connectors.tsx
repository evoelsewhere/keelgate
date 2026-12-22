'use client';

/**
 * @tier 3 — environments-scoped. An environment's connectors as chips, each with how many resources
 * it is limited to, clamped to two rows. Shared by the environments table and its card.
 */

import { TruncatingBadge } from '@keelgate/hades';
import { ClampedList } from '@keelgate/components';
import type { EnvironmentRow } from '../_types';

function connectorLabel(c: EnvironmentRow['connectors'][number]): string {
  const count = c.resources?.length ?? 0;
  if (count === 0) return c.connection;
  return `${c.connection} · ${count} ${count === 1 ? 'resource' : 'resources'}`;
}

export function EnvironmentConnectors({ connectors }: Pick<EnvironmentRow, 'connectors'>) {
  return (
    <ClampedList
      items={connectors}
      getKey={(c) => c.connection}
      renderItem={(c) => (
        <TruncatingBadge label={connectorLabel(c)} variant="outline" textColor="foreground" />
      )}
      noun="connectors"
      maxRows={2}
    />
  );
}
