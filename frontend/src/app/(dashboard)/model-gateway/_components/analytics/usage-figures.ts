/** @tier 3 — model-gateway-scoped. The figure strip of a usage page. */
import type { Metric } from '@keelgate/hades';
import { fmtNumCompact } from '@keelgate/utils';
import type { AnalyticsResponse } from '../../_types';
import { fmtDuration, fmtSpend } from './chart-format';

/** The labels alone, for the strip's placeholder. */
export const USAGE_FIGURES = ['Spend', 'Requests', 'Failed', 'Tokens', 'Latency'];

const percent = (share: number) => `${(share * 100).toFixed(1)}%`;

export function usageMetrics({ kpis, buckets }: AnalyticsResponse): Metric[] {
  const failed = buckets.reduce((sum, b) => sum + b.failed_requests, 0);
  return [
    { id: 'spend', label: 'Spend', value: fmtSpend(kpis.estimated_cost_usd) },
    { id: 'requests', label: 'Requests', value: fmtNumCompact(kpis.total_requests) },
    {
      id: 'failed',
      label: 'Failed',
      value: fmtNumCompact(failed),
      hint: `${percent(kpis.error_rate)} of requests`,
    },
    {
      id: 'tokens',
      label: 'Tokens',
      value: fmtNumCompact(kpis.total_tokens),
      hint: `${Math.round(kpis.cache_hit_rate * 100)}% from cache`,
    },
    { id: 'latency', label: 'Latency', value: fmtDuration(kpis.avg_latency_ms), hint: 'average' },
  ];
}
