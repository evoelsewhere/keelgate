'use client';

/**
 * @tier 3 — model-gateway-scoped. Promote to src/components/ if a second feature needs this.
 *
 * The three cards under the overview chart: model availability, top models by spend, and the most
 * recent requests. Each ends with the link to the page that holds the full list.
 */
import Link from 'next/link';
import {
  Button,
  Card,
  CardContent,
  CardFooter,
  CardHeader,
  CardTitle,
  Heading,
  Icon,
  Progress,
  Show,
  Stack,
  StatusDot,
  Text,
} from '@keelgate/hades';
import { LocalTime, useIsDesktop } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { fmtTime } from '@keelgate/utils';
import { fmtSpend } from './analytics/chart-format';
import type { AnalyticsCostByModel, InferenceUsageRecord, ModelRow } from '../_types';
import { StatusLabel } from './status-label';

function CardLink({ href, children }: { href: string; children: string }) {
  const isDesktop = useIsDesktop();
  return (
    <Button asChild variant="ghost" size={isDesktop ? 'sm' : 'lg'}>
      <Link href={href}>
        {children}
        <Icon name="arrow-right" size="2xs" />
      </Link>
    </Button>
  );
}

function countBy(values: string[]): [string, number][] {
  const counts = new Map<string, number>();
  for (const v of values) counts.set(v, (counts.get(v) ?? 0) + 1);
  return [...counts.entries()].sort((a, b) => b[1] - a[1]);
}

// ── Model availability ────────────────────────────────────────────────────────

export function ModelHealthCard({ models }: { models: ModelRow[] }) {
  const total = models.length;
  const available = models.filter((m) => m.status === 'available').length;
  const unavailable = total - available;
  const providers = countBy(models.map((m) => m.owned_by));

  return (
    <Card column>
      <CardHeader compact icon={<Icon name="server" />}>
        <CardTitle>Models</CardTitle>
      </CardHeader>
      <CardContent grow>
        {total === 0 ? (
          <Text size="caption" color="subtle">
            No model data available
          </Text>
        ) : (
          <Stack gap="comfortable">
            <Stack gap="snug">
              <Stack direction="horizontal" align="baseline" gap="tight">
                <Heading variant="metric">{available}</Heading>
                <Text size="supporting" color="muted">
                  / {total} available
                </Text>
              </Stack>
              <Progress label="Models available" value={(available / total) * 100} size="sm" />
              {unavailable > 0 ? (
                <StatusLabel status="error" size="caption" muted>
                  {`${unavailable} unavailable`}
                </StatusLabel>
              ) : null}
            </Stack>
            <Stack gap="snug">
              <Text size="caption" color="subtle" weight="emphasis">
                By provider
              </Text>
              <Stack gap="tight">
                {providers.slice(0, 6).map(([provider, count]) => (
                  <Stack
                    key={provider}
                    direction="horizontal"
                    align="center"
                    justify="between"
                    gap="snug"
                  >
                    <Text size="caption" color="muted" truncate title={provider}>
                      {provider}
                    </Text>
                    <Text size="caption" weight="emphasis" mono tabular>
                      {count}
                    </Text>
                  </Stack>
                ))}
                {providers.length > 6 ? (
                  <Text size="caption" color="subtle">
                    +{providers.length - 6} more
                  </Text>
                ) : null}
              </Stack>
            </Stack>
          </Stack>
        )}
      </CardContent>
      <CardFooter compact justify="between">
        <Text size="caption" color="subtle">
          {total} registered
        </Text>
        <CardLink href={APP_ROUTES.modelGateway.models}>View all</CardLink>
      </CardFooter>
    </Card>
  );
}

// ── Top models ────────────────────────────────────────────────────────────────

export function TopModelsCard({ costByModel }: { costByModel: AnalyticsCostByModel[] }) {
  const top = [...costByModel]
    .sort((a, b) => b.estimated_cost_usd - a.estimated_cost_usd)
    .slice(0, 5);
  const max = top.length > 0 ? top[0].estimated_cost_usd : 1;

  return (
    <Card column>
      <CardHeader compact icon={<Icon name="trending-up" />}>
        <CardTitle>Top models</CardTitle>
      </CardHeader>
      <CardContent grow>
        {top.length === 0 ? (
          <Text size="caption" color="subtle">
            No model usage in this period
          </Text>
        ) : (
          <Stack gap="cozy">
            {top.map((entry) => (
              <Stack key={entry.model_id} gap="tight">
                <Stack direction="horizontal" align="center" justify="between" gap="snug">
                  <Text size="caption" mono truncate title={entry.model_id}>
                    {entry.model_id}
                  </Text>
                  <Stack shrink>
                    <Text size="caption" color="muted" mono tabular>
                      {fmtSpend(entry.estimated_cost_usd)}
                    </Text>
                  </Stack>
                </Stack>
                <Progress
                  value={max > 0 ? (entry.estimated_cost_usd / max) * 100 : 0}
                  label={`${entry.model_id} spend`}
                  size="sm"
                />
              </Stack>
            ))}
          </Stack>
        )}
      </CardContent>
      <CardFooter compact justify="between">
        <Text size="caption" color="subtle">
          By spend, last 30 days
        </Text>
        <CardLink href={APP_ROUTES.modelGateway.analytics}>View analytics</CardLink>
      </CardFooter>
    </Card>
  );
}

// ── Recent requests ───────────────────────────────────────────────────────────

function latencyText(ms: number): string {
  return ms >= 1000 ? `${(ms / 1000).toFixed(1)}s` : `${ms}ms`;
}

export function RecentRequestsCard({ records }: { records: InferenceUsageRecord[] }) {
  return (
    <Card column>
      <CardHeader compact icon={<Icon name="scroll-text" />}>
        <CardTitle>Recent requests</CardTitle>
      </CardHeader>
      <CardContent grow>
        {records.length === 0 ? (
          <Text size="caption" color="subtle">
            No recent requests
          </Text>
        ) : (
          <Stack gap="cozy">
            {records.map((record) => {
              const failed = record.status !== 'success';
              const model = record.virtual_model_id ?? record.model_id;
              return (
                <Stack key={record.id} direction="horizontal" align="center" gap="snug">
                  <StatusDot
                    status={failed ? 'error' : 'healthy'}
                    size="sm"
                    role="img"
                    aria-label={failed ? 'Failed' : 'Succeeded'}
                  />
                  <Stack grow minWidth="none">
                    <Text size="caption" mono truncate title={model}>
                      {model}
                    </Text>
                  </Stack>
                  <Stack shrink>
                    <Text size="caption" color="muted" mono tabular>
                      {latencyText(record.latency_ms)}
                    </Text>
                  </Stack>
                  {/* The time is secondary; below 640 px the model name gets the room. */}
                  <Show above="sm">
                    <Text size="caption" color="subtle" mono tabular>
                      <LocalTime at={record.created_at} format={fmtTime} />
                    </Text>
                  </Show>
                </Stack>
              );
            })}
          </Stack>
        )}
      </CardContent>
      <CardFooter compact justify="between">
        <Text size="caption" color="subtle">
          Last {records.length} requests
        </Text>
        <CardLink href={APP_ROUTES.modelGateway.logs}>View all logs</CardLink>
      </CardFooter>
    </Card>
  );
}
