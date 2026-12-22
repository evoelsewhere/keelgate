'use client';

import { Grid, Stack } from '@keelgate/hades';
import { PageHeader } from '@keelgate/components';
import { StatCards } from './stat-cards';
import { SpendChart } from './spend-chart';
import { TokensChart } from './tokens-chart';
import { RequestsChart } from './requests-chart';
import { CostByModelChart } from './cost-by-model-chart';
import { LatencyChart } from './latency-chart';
import { STATS } from '../../_data/mock';

export function UsageTab() {
  return (
    <Stack direction="vertical" gap="comfortable">
      <PageHeader
        title="Usage"
        description="Detailed analytics for spend, tokens, and request volume across your inference gateway."
      />

      {/* KPI stat cards */}
      <StatCards stats={STATS} />

      {/* Spend and Tokens charts */}
      <Grid cols={{ base: 1, lg: 2 }} gap="comfortable">
        <SpendChart />
        <TokensChart />
      </Grid>

      {/* Requests chart — full width */}
      <RequestsChart />

      {/* Cost by model and Latency charts */}
      <Grid cols={{ base: 1, lg: 2 }} gap="comfortable">
        <CostByModelChart />
        <LatencyChart />
      </Grid>
    </Stack>
  );
}
