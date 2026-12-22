'use client';

import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  Progress,
  Stack,
  Text,
} from '@keelgate/hades';
import type { AnalyticsCostByModel } from '../../_types';

/** Rows listed before the rest are summed into "Other". */
const MAX_ROWS = 8;

function fmt(usd: number): string {
  return `$${usd.toFixed(2)}`;
}

function fmtShare(share: number): string {
  return share > 0 && share < 0.01 ? '<1%' : `${Math.round(share * 100)}%`;
}

interface ModelRow {
  model: string;
  cost: number;
}

// Models beyond the listed rows aggregate into "Other" so no spend is hidden.
function toRows(costByModel: AnalyticsCostByModel[]): ModelRow[] {
  const sorted = [...costByModel]
    .sort((a, b) => b.estimated_cost_usd - a.estimated_cost_usd)
    .map((m) => ({ model: m.model_id, cost: m.estimated_cost_usd }));
  if (sorted.length <= MAX_ROWS) return sorted;
  const head = sorted.slice(0, MAX_ROWS - 1);
  const rest = sorted.slice(MAX_ROWS - 1);
  return [...head, { model: 'Other', cost: rest.reduce((s, r) => s + r.cost, 0) }];
}

/** Spend by model as a bar list: one accent bar per model, longest first, scaled to the largest. */
export function AnalyticsCostByModelChart({
  costByModel,
}: {
  costByModel: AnalyticsCostByModel[];
}) {
  const rows = toRows(costByModel);
  const total = rows.reduce((s, r) => s + r.cost, 0);
  const peak = Math.max(0, ...rows.map((r) => r.cost));

  return (
    <Card column>
      <CardHeader compact>
        <CardTitle>Cost by model</CardTitle>
        <CardDescription>Spend distribution across models for selected period</CardDescription>
      </CardHeader>
      <CardContent>
        {rows.length === 0 ? (
          <Stack align="center" justify="center" paddingBlock="spacious">
            <Text size="supporting" color="subtle">
              No data for this period
            </Text>
          </Stack>
        ) : (
          <Stack gap="cozy" minWidth="none" data-slot="cost-by-model">
            {rows.map((row) => (
              <Stack key={row.model} gap="tight" minWidth="none">
                <Stack direction="horizontal" align="baseline" justify="between" gap="snug">
                  <Stack minWidth="none">
                    <Text size="supporting" mono truncate title={row.model}>
                      {row.model}
                    </Text>
                  </Stack>
                  <Stack direction="horizontal" align="baseline" gap="snug" shrink>
                    <Text as="span" size="supporting" weight="emphasis" mono tabular>
                      {fmt(row.cost)}
                    </Text>
                    <Text as="span" size="caption" color="subtle" mono tabular>
                      {fmtShare(total > 0 ? row.cost / total : 0)}
                    </Text>
                  </Stack>
                </Stack>
                <Progress
                  value={row.cost}
                  max={peak > 0 ? peak : 1}
                  size="sm"
                  label={`${row.model} spend`}
                />
              </Stack>
            ))}
          </Stack>
        )}
      </CardContent>
    </Card>
  );
}
