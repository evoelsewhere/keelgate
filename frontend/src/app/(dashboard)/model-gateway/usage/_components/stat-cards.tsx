import { Grid, StatusDot, Stack, Text } from '@keelgate/hades';
import { fmtUsd, fmtTokens, fmtNumCompact } from '@keelgate/utils';
import { Caption, KpiCard } from '../../_components/analytics/analytics-kpi-cards';

// ── Types ─────────────────────────────────────────────────────────────────────

export interface StatsShape {
  spend: { period: number; month: number; quarter: number; year: number };
  requests: { total: number; successful: number; errored: number };
  tokens: { period: number; month: number; quarter: number; year: number };
}

// ── Export ────────────────────────────────────────────────────────────────────

export interface StatCardsProps {
  stats: StatsShape;
}

export function StatCards({ stats }: StatCardsProps) {
  const { spend, requests, tokens } = stats;
  const successRate =
    requests.total > 0 ? ((requests.successful / requests.total) * 100).toFixed(1) : '0.0';

  return (
    <Grid cols={{ base: 1, md: 3 }} gap="comfortable">
      <KpiCard
        title="Costs"
        icon="dollar-sign"
        value={fmtUsd(spend.period)}
        caption={<Caption>Current billing period</Caption>}
        rows={[
          { label: 'This month', value: fmtUsd(spend.month) },
          { label: 'This quarter', value: fmtUsd(spend.quarter) },
          { label: 'This year', value: fmtUsd(spend.year) },
        ]}
      />
      <KpiCard
        title="Requests"
        icon="activity"
        value={fmtNumCompact(requests.total)}
        caption={
          <Stack direction="horizontal" align="center" gap="snug">
            <StatusDot status={requests.total > 0 ? 'healthy' : 'idle'} size="sm" aria-hidden />
            <Text size="caption" color="muted">
              {successRate}% success rate
            </Text>
          </Stack>
        }
        rows={[
          { label: 'Successful', value: fmtNumCompact(requests.successful) },
          { label: 'Failed', value: fmtNumCompact(requests.errored) },
        ]}
      />
      <KpiCard
        title="Tokens"
        icon="zap"
        value={fmtTokens(tokens.period)}
        caption={<Caption>Current billing period</Caption>}
        rows={[
          { label: 'This month', value: fmtTokens(tokens.month) },
          { label: 'This quarter', value: fmtTokens(tokens.quarter) },
          { label: 'This year', value: fmtTokens(tokens.year) },
        ]}
      />
    </Grid>
  );
}
