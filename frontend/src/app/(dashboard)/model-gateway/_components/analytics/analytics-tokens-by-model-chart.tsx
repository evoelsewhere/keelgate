'use client';

import { useMemo } from 'react';
import type { AnalyticsModelTokenBucket } from '../../_types';
import {
  AnalyticsLineChart,
  type LineChartRow,
  type LineChartSeries,
} from './analytics-line-chart';
import { fmtCompact } from './chart-format';
import { MAX_NAMED_SERIES, seriesStyle } from './chart-series';

const OTHER_KEY = 'otherModels';

function safeKey(modelId: string): string {
  return modelId.replace(/[^a-zA-Z0-9]/g, '_');
}

/** Model ids by total tokens, largest first. */
function rankModels(data: AnalyticsModelTokenBucket[]): string[] {
  const totals = new Map<string, number>();
  data.forEach((b) => totals.set(b.model_id, (totals.get(b.model_id) ?? 0) + b.total_tokens));
  return [...totals.entries()].sort((a, b) => b[1] - a[1]).map(([id]) => id);
}

/**
 * One row per date: a column for each of the top models and, when there are more models than the
 * chart can tell apart, one "Other" column summing the rest, so no usage is left out.
 */
function pivot(data: AnalyticsModelTokenBucket[], named: Set<string>): LineChartRow[] {
  const byDate = new Map<string, Record<string, number>>();
  data.forEach((b) => {
    const row = byDate.get(b.date) ?? {};
    const key = named.has(b.model_id) ? safeKey(b.model_id) : OTHER_KEY;
    row[key] = (row[key] ?? 0) + b.total_tokens;
    byDate.set(b.date, row);
  });
  return [...byDate.entries()]
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([date, values]) => ({ period: date, ...values }));
}

export function AnalyticsTokensByModelChart({
  tokensByModel,
}: {
  tokensByModel: AnalyticsModelTokenBucket[];
}) {
  const { series, rows } = useMemo(() => {
    const ranked = rankModels(tokensByModel);
    const top = ranked.slice(0, MAX_NAMED_SERIES);
    const restCount = ranked.length - top.length;
    const named: LineChartSeries[] = top.map((m, i) => ({
      key: safeKey(m),
      label: m,
      style: seriesStyle(i),
    }));
    if (restCount > 0) {
      named.push({
        key: OTHER_KEY,
        label: `Other (${restCount} ${restCount === 1 ? 'model' : 'models'})`,
        style: seriesStyle(MAX_NAMED_SERIES),
      });
    }
    return { series: named, rows: pivot(tokensByModel, new Set(top)) };
  }, [tokensByModel]);

  return (
    <AnalyticsLineChart
      title="Token usage by model"
      description="Total tokens per model over time; models beyond the top four are summed as Other"
      data={rows}
      series={series}
      formatValue={fmtCompact}
      axisWidth={44}
    />
  );
}
