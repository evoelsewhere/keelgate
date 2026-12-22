'use client';

import { Badge } from '@keelgate/hades';
import type { RoutingStrategy } from '../_types/catalog';
import { STRATEGY_LABELS } from '../_utils/catalog-constants';

export function StrategyBadge({ strategy }: { strategy: RoutingStrategy }) {
  return (
    <Badge size="sm" variant="outline">
      {STRATEGY_LABELS[strategy]}
    </Badge>
  );
}
