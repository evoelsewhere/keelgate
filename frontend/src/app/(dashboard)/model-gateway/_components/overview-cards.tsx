'use client';

/**
 * @tier 3 — model-gateway-scoped. The cards under the overview charts: the models that cost most,
 * the latest requests, and one line on model availability. Each ends with the link to the page
 * that holds the full list.
 */
import Link from 'next/link';
import {
  Button,
  Card,
  CardContent,
  CardFooter,
  CardHeader,
  CardTitle,
  Icon,
  Progress,
  Show,
  Stack,
  StatusDot,
  Text,
} from '@keelgate/hades';
import { useIsDesktop, useNow, useTimeZone } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { fmtTime } from '@keelgate/utils';
import { fmtDuration, fmtSpend } from './analytics/chart-format';
import { dayUnlessToday } from './log-words';
import type { AnalyticsCostByModel, InferenceUsageRecord, ModelRow } from '../_types';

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

// ── Models by spend ───────────────────────────────────────────────────────────

export function TopModelsCard({
  costByModel,
}: {
  /** Null when the spend did not load. */
  costByModel: AnalyticsCostByModel[] | null;
}) {
  const top = [...(costByModel ?? [])]
    .sort((a, b) => b.estimated_cost_usd - a.estimated_cost_usd)
    .slice(0, 5);
  const max = top[0]?.estimated_cost_usd ?? 0;

  return (
    <Card column>
      <CardHeader compact>
        <CardTitle>Models by spend, last 30 days</CardTitle>
      </CardHeader>
      <CardContent grow>
        {top.length === 0 ? (
          <Text size="supporting" color="muted">
            {costByModel === null ? 'Not available' : 'No spend in the last 30 days.'}
          </Text>
        ) : (
          <Stack gap="cozy">
            {top.map((entry) => (
              <Stack key={entry.model_id} gap="tight">
                <Stack direction="horizontal" align="center" justify="between" gap="snug">
                  <Text size="supporting" mono truncate title={entry.model_id}>
                    {entry.model_id}
                  </Text>
                  <Stack shrink>
                    <Text size="supporting" mono tabular>
                      {fmtSpend(entry.estimated_cost_usd)}
                    </Text>
                  </Stack>
                </Stack>
                <Progress
                  value={entry.estimated_cost_usd}
                  max={max > 0 ? max : 1}
                  label={`${entry.model_id} spend`}
                  size="sm"
                />
              </Stack>
            ))}
          </Stack>
        )}
      </CardContent>
      <CardFooter compact justify="end">
        <CardLink href={APP_ROUTES.modelGateway.analytics}>View analytics</CardLink>
      </CardFooter>
    </Card>
  );
}

// ── Recent requests ───────────────────────────────────────────────────────────

export function RecentRequestsCard({ records }: { records: InferenceUsageRecord[] }) {
  const now = useNow();
  const timeZone = useTimeZone();
  return (
    <Card column>
      <CardHeader compact>
        <CardTitle>Recent requests</CardTitle>
      </CardHeader>
      <CardContent grow>
        {records.length === 0 ? (
          <Text size="supporting" color="muted">
            No requests yet.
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
                    <Text size="supporting" mono truncate title={model}>
                      {model}
                    </Text>
                  </Stack>
                  <Stack shrink>
                    <Text size="caption" color="muted" mono tabular>
                      {fmtDuration(record.latency_ms)}
                    </Text>
                  </Stack>
                  {/* The time is secondary; below 640 px the model name gets the room. */}
                  <Show above="sm">
                    <Text size="caption" color="subtle" mono tabular>
                      {[
                        dayUnlessToday(record.created_at, now, timeZone),
                        fmtTime(record.created_at, timeZone),
                      ]
                        .filter(Boolean)
                        .join(', ')}
                    </Text>
                  </Show>
                </Stack>
              );
            })}
          </Stack>
        )}
      </CardContent>
      <CardFooter compact justify="end">
        <CardLink href={APP_ROUTES.modelGateway.logs}>View logs</CardLink>
      </CardFooter>
    </Card>
  );
}

// ── Model availability ────────────────────────────────────────────────────────

/** How many unavailable models are named before the rest are counted. */
const NAMED = 3;

export function ModelAvailability({ models }: { models: ModelRow[] }) {
  if (models.length === 0) return null;
  const down = models.filter((m) => m.status !== 'available');
  const more = down.length - NAMED;

  return (
    <Card>
      <CardContent padded compact>
        {/* On a phone the link takes its own row and lines up with the card footers above. */}
        <Stack
          direction={{ base: 'vertical', md: 'horizontal' }}
          align="stretch"
          justify="between"
          gap="snug"
        >
          <Stack gap="tight" minWidth="none">
            <Text size="supporting" weight="emphasis">
              {models.length - down.length} of {models.length} models available
            </Text>
            {down.length > 0 && (
              <Text size="supporting" color="muted">
                {`Unavailable: ${down
                  .slice(0, NAMED)
                  .map((m) => m.name)
                  .join(', ')}${more > 0 ? ` and ${more} more` : ''}`}
              </Text>
            )}
          </Stack>
          <Stack direction="horizontal" align="center" justify="end">
            <CardLink href={APP_ROUTES.modelGateway.models}>View models</CardLink>
          </Stack>
        </Stack>
      </CardContent>
    </Card>
  );
}
