'use client';

/** @tier 3 — dashboard-scoped. The widgets about what surrounds the agents: triggers, events, integrations. */

import { Icon, Stack, StatusDot, Text } from '@keelgate/hades';
import { PROVIDER_LABEL, ProviderLogo, triggerKindIcon } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import type { EventPage, Integration, Trigger, TriggerList } from '@keelgate/shared/api';
import { eventSummary, eventTone, principalName } from '../../events/_types';
import type { DashboardPeriod } from '../../_preferences/preferences.schema';
import { triggerWindow } from '../_lib/widgets';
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

export function TriggersWidget({ period }: { period: DashboardPeriod }) {
  return (
    <Loaded<{ data: TriggerList }>
      url={ApiRoute.triggers.list({ window: triggerWindow(period) })}
      what="Triggers"
    >
      {({ data: { triggers, stats } }) => {
        if (triggers.length === 0) return <WidgetEmpty>No trigger starts work yet</WidgetEmpty>;
        const busiest = [...triggers]
          .sort((a, b) => (b.stats?.deliveries ?? 0) - (a.stats?.deliveries ?? 0))
          .slice(0, 6);
        return (
          <Stack gap="snug">
            {stats && (
              <Text size="supporting" color="muted" tabular>
                {`${count(stats.deliveries)} received, ${count(stats.started)} started, ${count(stats.failed)} failed`}
              </Text>
            )}
            <LinkRows>
              {busiest.map((t) => (
                <LinkRow
                  key={t.id}
                  leading={<Icon name={triggerKindIcon(t.kind)} size="sm" color="muted" />}
                  title={t.name}
                  detail={triggerDetail(t)}
                  href={APP_ROUTES.trigger(t.id)}
                  at={t.stats?.last_fired_at ?? undefined}
                />
              ))}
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
