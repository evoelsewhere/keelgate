'use client';

import { MODEL_COSTS } from '../../_data/mock';
import { AnalyticsCostByModelChart } from '../../_components/analytics/analytics-cost-by-model-chart';

const COST_BY_MODEL = MODEL_COSTS.map((row) => ({
  model_id: row.model,
  estimated_cost_usd: row.cost,
}));

/** Current billing period spend by model, drawn like the Analytics page's cost by model. */
export function CostByModelChart() {
  return <AnalyticsCostByModelChart costByModel={COST_BY_MODEL} />;
}
