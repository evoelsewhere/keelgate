'use client';

/** @tier 3 — dashboard-scoped. The factories: what each works on and what it did. */

import { ListItem, Stack, StatusDot, Text } from '@keelgate/hades';
import { RowLink, useIsWide } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import { fmtUsd, plural } from '@keelgate/utils';
import type { Factory, FactoryActivity, TriggerList } from '@keelgate/shared/api';
import { useHasScopeWithin } from '../../_components/permissions-provider';
import type { DashboardPeriod, WidgetSize } from '../../_preferences/preferences.schema';
import {
  factoryState,
  factoryTriggers,
  inWork,
  orMore,
  waitsForReply,
} from '../../factories/_lib/factory-words';
import { toTriggerRow, type TriggerRow } from '../../triggers/_types';
import { useResource } from '../_hooks/use-resource';
import { triggerWindow } from '../_lib/widgets';
import { LinkRows, Loaded, WidgetEmpty } from './widget-parts';

/** Each factory is one more read, and the page of all of them is a click away. */
const SHOWN = 6;

/** "4 tickets in work, 1 waits for a reply, 168 runs for $41.20" */
export function factoryWords(a: FactoryActivity): string {
  const [working, waiting] = [inWork(a), waitsForReply(a)];
  return [
    working > 0 ? `${plural(working, 'ticket', 'tickets')} in work` : 'nothing in work',
    waiting > 0 && `${waiting} ${waiting === 1 ? 'waits' : 'wait'} for a reply`,
    a.runs > 0
      ? `${orMore(a.runs, a.capped)} ${a.runs === 1 ? 'run' : 'runs'} for ${fmtUsd(a.cost_usd)}${a.capped ? '+' : ''}`
      : 'no runs',
  ]
    .filter(Boolean)
    .join(', ');
}

/** One figure of a factory, in a column that lines up from factory to factory. */
function Figure({ children, attention }: { children: string; attention?: boolean }) {
  return (
    <Stack shrink={false} align="end" style={{ width: '5.5rem' }}>
      <Text
        as="span"
        size="caption"
        color={attention ? 'status-degraded' : 'muted'}
        tabular
        style={{ whiteSpace: 'nowrap' }}
      >
        {children}
      </Text>
    </Stack>
  );
}

/** Tickets in work, those that wait for a reply, the runs and what they cost. */
function Figures({ activity: a }: { activity: FactoryActivity }) {
  const [working, waiting] = [inWork(a), waitsForReply(a)];
  return (
    <>
      <Figure>{`${working} in work`}</Figure>
      {/* The column stays when none waits, so that the ones after it do not move. */}
      <Figure attention>{waiting > 0 ? `${waiting} waiting` : ''}</Figure>
      <Figure>
        {a.runs > 0 ? `${orMore(a.runs, a.capped)} ${a.runs === 1 ? 'run' : 'runs'}` : 'no runs'}
      </Figure>
      <Figure>{a.runs > 0 ? `${fmtUsd(a.cost_usd)}${a.capped ? '+' : ''}` : ''}</Figure>
    </>
  );
}

function FactoryRow({
  factory,
  triggers,
  columns,
}: {
  factory: Factory;
  triggers: TriggerRow[];
  /** The figures stand in columns where the widget has the width for them, and on one line where not. */
  columns: boolean;
}) {
  const { resource } = useResource<FactoryActivity>(ApiRoute.factories.activity(factory.id));
  const state = factoryState(factory, triggers);
  const waits = resource.status === 'ready' && waitsForReply(resource.data) > 0;
  const line =
    resource.status === 'ready'
      ? factoryWords(resource.data)
      : resource.status === 'failed'
        ? 'its figures did not load'
        : 'loading';
  return (
    <ListItem>
      <Stack
        direction="horizontal"
        align="center"
        gap="cozy"
        position="relative"
        paddingBlock="snug"
        paddingInline="snug"
        minWidth="none"
      >
        <Stack align="center" justify="center" shrink={false} style={{ width: 16 }}>
          <StatusDot
            status={state.tone === 'healthy' && waits ? 'degraded' : state.tone}
            size="sm"
            aria-hidden
          />
        </Stack>
        <Stack gap="none" grow minWidth="none">
          <RowLink href={APP_ROUTES.factories.detail(factory.id)} weight="emphasis">
            {factory.name}
          </RowLink>
          {/* A factory that is in step needs no word about it. */}
          {columns && state.tone !== 'healthy' && (
            <Text size="caption" color="muted" truncate>
              {state.text}
            </Text>
          )}
          {!columns && (
            <Text size="caption" color="muted" truncate>
              {state.tone === 'healthy' ? line : `${state.text}, ${line}`}
            </Text>
          )}
        </Stack>
        {columns && (
          <Stack direction="horizontal" align="center" gap="none" shrink={false}>
            {resource.status === 'ready' ? (
              <Figures activity={resource.data} />
            ) : (
              <Text as="span" size="caption" color="muted">
                {line}
              </Text>
            )}
          </Stack>
        )}
      </Stack>
    </ListItem>
  );
}

export function FactoriesWidget({
  period,
  size = 'full',
}: {
  period: DashboardPeriod;
  size?: WidgetSize;
}) {
  const wide = useIsWide();
  const mayTriggers = useHasScopeWithin('triggers:read');
  const { resource } = useResource<{ data: TriggerList }>(
    mayTriggers ? ApiRoute.triggers.list({ window: triggerWindow(period) }) : null,
  );
  const triggers =
    resource.status === 'ready' ? resource.data.data.triggers.map(toTriggerRow) : null;
  return (
    <Loaded<{ factories: Factory[] }> url={ApiRoute.factories.list()} what="Factories" rows={2}>
      {({ factories }) =>
        factories.length === 0 ? (
          <WidgetEmpty>No factory yet</WidgetEmpty>
        ) : (
          <LinkRows>
            {factories.slice(0, SHOWN).map((f) => (
              <FactoryRow
                key={f.id}
                factory={f}
                triggers={factoryTriggers(f, triggers)}
                columns={wide && size === 'full'}
              />
            ))}
          </LinkRows>
        )
      }
    </Loaded>
  );
}
