'use client';

import {
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  Grid,
  Heading,
  Icon,
  Separator,
  Stack,
  StatusDot,
  Text,
} from '@keelgate/hades';
import type { IconName } from '@keelgate/hades';
import type { AnalyticsKPIs } from '../../_types';
import { fmtSpend } from './chart-format';

// ── Helpers ───────────────────────────────────────────────────────────────────

function fmtTokens(n: number) {
  if (n >= 1_000_000_000) return `${(n / 1_000_000_000).toFixed(1)}B`;
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(0)}K`;
  return n.toLocaleString();
}

function fmtReqs(n: number) {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}K`;
  return n.toLocaleString();
}

function fmtPct(r: number) {
  return `${(r * 100).toFixed(1)}%`;
}

function fmtMs(ms: number) {
  return `${Math.round(ms)}ms`;
}

// ── Card ──────────────────────────────────────────────────────────────────────

export interface KpiRow {
  label: string;
  value: string;
}

export interface KpiCardProps {
  title: string;
  icon: IconName;
  value: string;
  /** The line under the figure: what it covers, or a status dot with a rate. */
  caption: React.ReactNode;
  rows: KpiRow[];
}

/** One headline figure, what it covers, and the figures it is made of. */
export function KpiCard({ title, icon, value, caption, rows }: KpiCardProps) {
  return (
    <Card column>
      <CardHeader compact icon={<Icon name={icon} />}>
        <CardTitle>{title}</CardTitle>
      </CardHeader>
      <CardContent>
        <Stack gap="cozy" minWidth="none">
          <Stack gap="tight" minWidth="none">
            <Heading variant="metric">{value}</Heading>
            {caption}
          </Stack>
          <Stack gap="none">
            {rows.map((row) => (
              <Stack key={row.label} gap="none">
                <Separator />
                <Stack
                  direction="horizontal"
                  align="center"
                  justify="between"
                  gap="snug"
                  paddingBlock="snug"
                >
                  <Text size="supporting" color="muted">
                    {row.label}
                  </Text>
                  <Text size="supporting" weight="emphasis" mono tabular>
                    {row.value}
                  </Text>
                </Stack>
              </Stack>
            ))}
          </Stack>
        </Stack>
      </CardContent>
    </Card>
  );
}

export function Caption({ children }: { children: string }) {
  return (
    <Text size="caption" color="muted">
      {children}
    </Text>
  );
}

// ── Export ────────────────────────────────────────────────────────────────────

export function AnalyticsKPICards({ kpis }: { kpis: AnalyticsKPIs }) {
  const failed = Math.round(kpis.total_requests * kpis.error_rate);
  const successful = kpis.total_requests - failed;
  const successRate = kpis.total_requests > 0 ? 1 - kpis.error_rate : 0;

  return (
    <Grid cols={{ base: 1, sm: 2, lg: 4 }} gap="comfortable">
      <KpiCard
        title="Cost"
        icon="dollar-sign"
        value={fmtSpend(kpis.estimated_cost_usd)}
        caption={<Caption>Selected period</Caption>}
        rows={[
          { label: 'Cache hit rate', value: fmtPct(kpis.cache_hit_rate) },
          { label: 'Error rate', value: fmtPct(kpis.error_rate) },
        ]}
      />
      <KpiCard
        title="Requests"
        icon="activity"
        value={fmtReqs(kpis.total_requests)}
        caption={
          <Stack direction="horizontal" align="center" gap="snug">
            <StatusDot
              status={kpis.total_requests > 0 ? 'healthy' : 'idle'}
              size="sm"
              aria-hidden
            />
            <Text size="caption" color="muted">
              {fmtPct(successRate)} success rate
            </Text>
          </Stack>
        }
        rows={[
          { label: 'Successful', value: fmtReqs(successful) },
          { label: 'Failed', value: fmtReqs(failed) },
        ]}
      />
      <KpiCard
        title="Tokens"
        icon="zap"
        value={fmtTokens(kpis.total_tokens)}
        caption={<Caption>Total consumed</Caption>}
        rows={[
          { label: 'Input', value: fmtTokens(kpis.prompt_tokens) },
          { label: 'Output', value: fmtTokens(kpis.completion_tokens) },
          { label: 'Cache read', value: fmtTokens(kpis.cache_read_tokens) },
          { label: 'Cache write', value: fmtTokens(kpis.cache_creation_tokens) },
        ]}
      />
      <KpiCard
        title="Latency"
        icon="clock"
        value={fmtMs(kpis.avg_latency_ms)}
        caption={<Caption>Average</Caption>}
        rows={[
          { label: 'p95', value: fmtMs(kpis.p95_latency_ms) },
          { label: 'p99', value: fmtMs(kpis.p99_latency_ms) },
        ]}
      />
    </Grid>
  );
}
