'use client';

/**
 * @tier 3 — dashboard-scoped. One widget on the grid: its title, what it covers and where to see
 * more, around its content. While the dashboard is arranged, the controls take the link's place and
 * the content does not react.
 */

import type { DragEvent, ReactNode } from 'react';
import Link from 'next/link';
import { Anchor, Button, Card, CardTitle, Grid, Icon, Stack, Text } from '@keelgate/hades';
import { APP_ROUTES } from '@keelgate/lib/routing';
import type { DashboardPeriod, WidgetSize } from '../../_preferences/preferences.schema';
import { triggerWindow, usageDays, type ShownWidget, type WidgetId } from '../_lib/widgets';
import {
  AttentionWidget,
  LiveWidget,
  OverviewWidget,
  RecentWidget,
  ResultsWidget,
} from './run-widgets';
import {
  BudgetsWidget,
  MyUsageWidget,
  SpendAgentsWidget,
  SpendModelsWidget,
  SpendWidget,
} from './spend-widgets';
import { EventsWidget, IntegrationsWidget, TriggersWidget } from './platform-widgets';
import {
  AgentHealthWidget,
  FailuresWidget,
  QueueWidget,
  RunTrendWidget,
} from './monitoring-run-widgets';
import {
  CapacityWidget,
  ModelFailuresWidget,
  ModelHealthWidget,
  SandboxesWidget,
  ServicesWidget,
} from './monitoring-platform-widgets';

import { FactoriesWidget } from './factories-widget';

const CONTENT: Record<
  WidgetId,
  (props: { period: DashboardPeriod; size: WidgetSize }) => ReactNode
> = {
  overview: OverviewWidget,
  attention: AttentionWidget,
  live: LiveWidget,
  spend: SpendWidget,
  'spend-agents': SpendAgentsWidget,
  'spend-models': SpendModelsWidget,
  recent: RecentWidget,
  results: ResultsWidget,
  triggers: TriggersWidget,
  events: EventsWidget,
  budgets: BudgetsWidget,
  integrations: IntegrationsWidget,
  'my-usage': MyUsageWidget,
  'run-trend': RunTrendWidget,
  failures: FailuresWidget,
  queue: QueueWidget,
  capacity: CapacityWidget,
  'model-health': ModelHealthWidget,
  'model-failures': ModelFailuresWidget,
  'agent-health': AgentHealthWidget,
  sandboxes: SandboxesWidget,
  services: ServicesWidget,
  factories: FactoriesWidget,
};

/** Where a widget's subject has its own page. */
const MORE: Partial<Record<WidgetId, { label: string; href: string }>> = {
  live: { label: 'Open runs', href: `${APP_ROUTES.runs}?quick=active` },
  'spend-agents': { label: 'Open agents', href: APP_ROUTES.agents.list },
  recent: { label: 'Open runs', href: APP_ROUTES.runs },
  triggers: { label: 'Open triggers', href: APP_ROUTES.triggers },
  events: { label: 'Open events', href: APP_ROUTES.events },
  budgets: { label: 'Open agents', href: APP_ROUTES.agents.list },
  integrations: { label: 'Open integrations', href: APP_ROUTES.integrations.list },
  'my-usage': { label: 'Open usage', href: APP_ROUTES.modelGateway.myUsage },
  'run-trend': { label: 'Open runs', href: APP_ROUTES.runs },
  failures: { label: 'Open failed runs', href: `${APP_ROUTES.runs}?quick=failed` },
  queue: { label: 'Open runs', href: `${APP_ROUTES.runs}?quick=active` },
  'model-health': { label: 'Open analytics', href: APP_ROUTES.modelGateway.analytics },
  'model-failures': {
    label: 'Open logs',
    href: `${APP_ROUTES.modelGateway.logs}?status=failed`,
  },
  'agent-health': { label: 'Open agents', href: APP_ROUTES.agents.list },
  sandboxes: { label: 'Open environments', href: APP_ROUTES.environments },
  services: { label: 'Open settings', href: APP_ROUTES.platformSettings },
  factories: { label: 'Open factories', href: APP_ROUTES.factories.list },
};

/** The widgets that show how things are at the moment, whatever the period. */
const NOW: readonly WidgetId[] = ['queue', 'capacity', 'services'];

/** What a widget covers, where that is not the period the page is set to. */
function coverage(id: WidgetId, period: DashboardPeriod): string | null {
  if (NOW.includes(id)) return 'now';
  if (id === 'sandboxes') return 'last 30 days';
  if (id === 'factories') return 'last 7 days';
  if (id === 'triggers' && triggerWindow(period) !== period) return 'last 7 days';
  if (id === 'my-usage' && period === '24h') return `last ${usageDays(period)} days`;
  return null;
}

export type MoveDirection = 'earlier' | 'later';

/** The id of a move button, which keeps the focus as its widget changes place. */
export const moveButtonId = (id: string, direction: MoveDirection) => `widget-${id}-${direction}`;

export interface WidgetArranging {
  first: boolean;
  last: boolean;
  dragging: boolean;
  dropTarget: boolean;
  onMove: (direction: MoveDirection) => void;
  onResize: () => void;
  onRemove: () => void;
  onDragStart: () => void;
  onDragOver: () => void;
  onDragEnd: () => void;
  onDrop: () => void;
}

function ArrangeControls({
  widget,
  arranging,
}: {
  widget: ShownWidget;
  arranging: WidgetArranging;
}) {
  const { info, size } = widget;
  return (
    <Stack direction="horizontal" align="center" gap="tight" shrink>
      <Button
        id={moveButtonId(info.id, 'earlier')}
        variant="ghost"
        size="icon-sm"
        aria-label={`Move ${info.title} earlier`}
        disabled={arranging.first}
        onClick={() => arranging.onMove('earlier')}
      >
        <Icon name="arrow-up" size="sm" />
      </Button>
      <Button
        id={moveButtonId(info.id, 'later')}
        variant="ghost"
        size="icon-sm"
        aria-label={`Move ${info.title} later`}
        disabled={arranging.last}
        onClick={() => arranging.onMove('later')}
      >
        <Icon name="arrow-down" size="sm" />
      </Button>
      <Button
        variant="ghost"
        size="xs"
        aria-label={`Make ${info.title} ${size === 'full' ? 'half' : 'full'} width`}
        onClick={arranging.onResize}
      >
        {size === 'full' ? 'Half width' : 'Full width'}
      </Button>
      <Button
        variant="ghost"
        size="icon-sm"
        aria-label={`Remove ${info.title}`}
        onClick={arranging.onRemove}
      >
        <Icon name="close" size="sm" />
      </Button>
    </Stack>
  );
}

export function WidgetCard({
  widget,
  period,
  arranging,
}: {
  widget: ShownWidget;
  period: DashboardPeriod;
  /** Set while the dashboard is arranged. */
  arranging?: WidgetArranging;
}) {
  const { info, size } = widget;
  const Content = CONTENT[info.id];
  const more = MORE[info.id];
  const covers = coverage(info.id, period);
  // The figures at a glance are a card of their own; a title above them would say nothing more.
  const bare = info.id === 'overview';
  const place = { gridColumn: size === 'full' ? '1 / -1' : 'auto', minWidth: 0 };

  if (bare && !arranging)
    return (
      <Grid style={place} role="region" aria-label={info.title}>
        <Content period={period} size={size} />
      </Grid>
    );

  return (
    <Card
      column
      role="region"
      aria-label={info.title}
      selected={arranging?.dropTarget ?? false}
      selectedVariant="outline"
      style={{
        ...place,
        ...(arranging && { cursor: 'grab' }),
        ...(arranging?.dragging && { opacity: 0.4 }),
      }}
      {...(arranging && {
        draggable: true,
        onDragStart: (e: DragEvent) => {
          e.dataTransfer.effectAllowed = 'move';
          // Firefox starts no drag without data.
          e.dataTransfer.setData('text/plain', info.id);
          arranging.onDragStart();
        },
        onDragOver: (e: DragEvent) => {
          e.preventDefault();
          arranging.onDragOver();
        },
        onDragEnd: arranging.onDragEnd,
        onDrop: (e: DragEvent) => {
          e.preventDefault();
          arranging.onDrop();
        },
      })}
    >
      <Stack
        direction="horizontal"
        align="center"
        justify="between"
        gap="snug"
        wrap
        paddingInline="comfortable"
        style={{ minHeight: 44, paddingBlock: 6 }}
      >
        <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
          {arranging && <Icon name="grip-vertical" size="sm" color="muted" cursorGrab />}
          <CardTitle>{info.title}</CardTitle>
          {covers && (
            <Text size="caption" color="subtle">
              {covers}
            </Text>
          )}
        </Stack>
        {arranging ? (
          <ArrangeControls widget={widget} arranging={arranging} />
        ) : (
          more && (
            <Anchor asChild size="sm">
              <Link href={more.href}>{more.label}</Link>
            </Anchor>
          )
        )}
      </Stack>
      <Stack
        grow
        gap="none"
        paddingInline="comfortable"
        paddingBottom="comfortable"
        minWidth="none"
      >
        {arranging ? (
          <Grid inert style={{ opacity: 0.6, minWidth: 0 }}>
            <Content period={period} size={size} />
          </Grid>
        ) : (
          <Content period={period} size={size} />
        )}
      </Stack>
    </Card>
  );
}
