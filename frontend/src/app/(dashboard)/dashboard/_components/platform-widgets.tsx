'use client';

/** @tier 3 — dashboard-scoped. The widgets about what surrounds the agents: triggers, events, integrations. */

import { Icon, Stack, StatusDot, Text } from '@keelgate/hades';
import { PROVIDER_LABEL, ProviderLogo, triggerKindIcon, useTimeZone } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import type { EventPage, Integration, Trigger, TriggerList } from '@keelgate/shared/api';
import { eventSummary, eventTone, principalName } from '../../events/_types';
import type { DashboardPeriod } from '../../_preferences/preferences.schema';
import { fmtDuration } from '../../model-gateway/_components/analytics/chart-format';
import { countOf, deliveryBuckets, failingSince } from '../_lib/monitoring';
import { triggerWindow } from '../_lib/widgets';
import { BucketChart } from './bucket-chart';
import { LinkRow, LinkRows, Loaded, WidgetEmpty } from './widget-parts';

const count = (n: number) => n.toLocaleString('en-US');

function triggerDetail(t: Trigger): string {
  if (t.auto_paused_at && !t.enabled) return 'paused itself';
  if (!t.enabled) return 'turned off';
  const { deliveries = 0, started = 0, failed = 0 } = t.stats ?? {};
  if (deliveries === 0) return 'no deliveries';
  return [
    `${count(deliveries)} received`,
    `${count(started)} started`,
    failed ? `${count(failed)} failed` : '',
  ]
    .filter(Boolean)
    .join(', ');
}

/**
 * How many deliveries arrived. The chart counts outcomes, one for each listed trigger that a
 * delivery reached, so where the two differ the line says what they count.
 */
function received(deliveries: number, outcomes: number): string {
  const arrived = `${countOf(deliveries, 'delivery', 'deliveries')} received`;
  if (deliveries === outcomes) return arrived;
  if (outcomes === 0) return `${arrived}, none reached a trigger below`;
  return `${arrived}. The chart counts each one once for every trigger it reached, and not at all if it reached none.`;
}

/** What a delivery's way to its run took, in the middle and at worst for 95%. */
function DispatchTimes({ stats }: { stats: NonNullable<TriggerList['stats']> }) {
  const { dispatch_p50_ms: middle, dispatch_p95_ms: most } = stats;
  if (middle === null || most === null) return null;
  return (
    <Text size="caption" color="muted" tabular>
      {`A run starts ${fmtDuration(middle)} after its delivery arrives, 95% within ${fmtDuration(most)}`}
    </Text>
  );
}

export function TriggersWidget({ period }: { period: DashboardPeriod }) {
  const timeZone = useTimeZone();
  const window = triggerWindow(period);
  return (
    <Loaded<{ data: TriggerList }> url={ApiRoute.triggers.list({ window })} what="Triggers">
      {({ data: { triggers, stats } }) => {
        if (triggers.length === 0) return <WidgetEmpty>No trigger starts work yet</WidgetEmpty>;
        const failing = new Map(
          triggers.flatMap((t) => {
            const since = failingSince(t);
            return since === null ? [] : [[t.id, since] as const];
          }),
        );
        const shown = [...triggers]
          .sort(
            (a, b) =>
              Number(failing.has(b.id)) - Number(failing.has(a.id)) ||
              (b.stats?.deliveries ?? 0) - (a.stats?.deliveries ?? 0),
          )
          .slice(0, 6);
        const buckets = deliveryBuckets(triggers);
        const outcomes = buckets.reduce((n, b) => n + b.started + b.failed + b.skipped, 0);
        /** "14:00", or "Dec 20, 12:00" over several days. */
        const at = (iso: string, withDay = window === '7d') =>
          new Date(iso).toLocaleString('en-US', {
            ...(withDay && { month: 'short', day: 'numeric' }),
            hour: '2-digit',
            minute: '2-digit',
            hourCycle: 'h23',
            timeZone,
          });
        return (
          <Stack gap="snug">
            {stats && (
              <Text size="supporting" color="muted" tabular>
                {received(stats.deliveries, outcomes)}
              </Text>
            )}
            {outcomes > 0 && (
              <BucketChart
                height={120}
                label={`Deliveries in the last ${window === '7d' ? '7 days' : '24 hours'}, by what came of them`}
                series={[
                  { key: 'started', label: 'Started' },
                  { key: 'failed', label: 'Failed' },
                  { key: 'skipped', label: 'Skipped' },
                ]}
                rows={buckets.map((b) => ({
                  ...b,
                  label:
                    window === '7d'
                      ? new Date(b.start).toLocaleDateString('en-US', {
                          weekday: 'short',
                          timeZone,
                        })
                      : at(b.start),
                  title: `from ${at(b.start)}`,
                }))}
              />
            )}
            {stats && <DispatchTimes stats={stats} />}
            <LinkRows>
              {shown.map((t) => {
                const since = failing.get(t.id);
                return (
                  <LinkRow
                    key={t.id}
                    leading={
                      <Stack direction="horizontal" align="center" gap="snug">
                        {since !== undefined && <StatusDot status="error" size="sm" aria-hidden />}
                        <Icon name={triggerKindIcon(t.kind)} size="sm" color="muted" />
                      </Stack>
                    }
                    title={t.name}
                    detail={
                      since === undefined
                        ? triggerDetail(t)
                        : `nothing started since ${at(since)}, ${triggerDetail(t)}`
                    }
                    href={APP_ROUTES.trigger(t.id)}
                    at={t.stats?.last_fired_at ?? undefined}
                  />
                );
              })}
            </LinkRows>
          </Stack>
        );
      }}
    </Loaded>
  );
}

export function EventsWidget() {
  return (
    <Loaded<{ data: EventPage }>
      url={ApiRoute.events.page(new URLSearchParams({ limit: '7' }))}
      what="Events"
      rows={7}
    >
      {({ data: { events } }) =>
        events.length === 0 ? (
          <WidgetEmpty>Nothing has happened yet</WidgetEmpty>
        ) : (
          <LinkRows>
            {events.map(({ seq, event }) => {
              const tone = eventTone(event.type);
              return (
                <LinkRow
                  key={seq}
                  leading={
                    <StatusDot status={tone === 'muted' ? 'idle' : tone} size="sm" aria-hidden />
                  }
                  title={eventSummary(event)}
                  detail={principalName(event)}
                  href={APP_ROUTES.events}
                  at={event.time}
                />
              );
            })}
          </LinkRows>
        )
      }
    </Loaded>
  );
}

export function IntegrationsWidget() {
  return (
    <Loaded<{ data: { integrations: Integration[] } }>
      url={ApiRoute.integrations.list()}
      what="Integrations"
    >
      {({ data: { integrations } }) =>
        integrations.length === 0 ? (
          <WidgetEmpty>Nothing is connected yet</WidgetEmpty>
        ) : (
          <LinkRows>
            {/* The ones with a fault first. */}
            {[...integrations]
              .sort((a, b) => Number(Boolean(b.fault)) - Number(Boolean(a.fault)))
              .slice(0, 7)
              .map((i) => (
                <LinkRow
                  key={i.name}
                  leading={<ProviderLogo provider={i.provider} />}
                  title={i.display_name || i.name}
                  detail={`${PROVIDER_LABEL[i.provider]}, ${i.fault?.reason ?? (i.state === 'connecting' ? 'connecting' : 'connected')}`}
                  href={APP_ROUTES.integrations.detail(i.name)}
                />
              ))}
          </LinkRows>
        )
      }
    </Loaded>
  );
}
