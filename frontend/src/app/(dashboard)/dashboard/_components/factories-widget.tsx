'use client';

/** @tier 3 — dashboard-scoped. The factories: what each works on and what it did. */

import { Stack, StatusDot } from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import { fmtUsd, plural } from '@keelgate/utils';
import type { FactoryActivity, RepositoryImport, TriggerList } from '@keelgate/shared/api';
import { useHasScope } from '../../_components/permissions-provider';
import type { DashboardPeriod } from '../../_preferences/preferences.schema';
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
import { LinkRow, LinkRows, Loaded, WidgetEmpty } from './widget-parts';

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

function FactoryRow({ factory, triggers }: { factory: RepositoryImport; triggers: TriggerRow[] }) {
  const { resource } = useResource<FactoryActivity>(
    ApiRoute.repositoryImports.activity(factory.id),
  );
  const state = factoryState(factory, triggers);
  const figures =
    resource.status === 'ready'
      ? factoryWords(resource.data)
      : resource.status === 'failed'
        ? 'its figures did not load'
        : 'loading';
  const waits = resource.status === 'ready' && waitsForReply(resource.data) > 0;
  return (
    <LinkRow
      leading={
        <Stack align="center" justify="center" style={{ width: 16 }}>
          <StatusDot
            status={state.tone === 'healthy' && waits ? 'degraded' : state.tone}
            size="sm"
            aria-hidden
          />
        </Stack>
      }
      title={factory.name}
      // A factory that is in step needs no word about it.
      detail={state.tone === 'healthy' ? figures : `${state.text}, ${figures}`}
      href={APP_ROUTES.factories.detail(factory.id)}
    />
  );
}

export function FactoriesWidget({ period }: { period: DashboardPeriod }) {
  const mayTriggers = useHasScope('triggers:read');
  const { resource } = useResource<{ data: TriggerList }>(
    mayTriggers ? ApiRoute.triggers.list({ window: triggerWindow(period) }) : null,
  );
  const triggers =
    resource.status === 'ready' ? resource.data.data.triggers.map(toTriggerRow) : null;
  return (
    <Loaded<{ imports: RepositoryImport[] }>
      url={ApiRoute.repositoryImports.list()}
      what="Factories"
      rows={2}
    >
      {({ imports }) =>
        imports.length === 0 ? (
          <WidgetEmpty>No factory is imported yet</WidgetEmpty>
        ) : (
          <LinkRows>
            {imports.slice(0, SHOWN).map((f) => (
              <FactoryRow key={f.id} factory={f} triggers={factoryTriggers(f, triggers)} />
            ))}
          </LinkRows>
        )
      }
    </Loaded>
  );
}
