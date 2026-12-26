import type { Decorator, Meta, StoryObj } from '@storybook/react';
import { Grid, Stack, TooltipProvider } from '@keelgate/hades';
import { PHONE } from '@keelgate/components/story-viewports';
import { mockApi, type MockRoutes } from '@keelgate/storybook/mock-api';
import { sessionRoutes } from '@keelgate/storybook/dashboard-frame';
import { PermissionsProvider } from '../../_components/permissions-provider';
import type { DashboardPeriod } from '../../_preferences/preferences.schema';
import { ResourceProvider } from '../_hooks/use-resource';
import { WIDGETS } from '../_lib/widgets';
import {
  dashboardRoutes,
  failingDashboardRoutes,
  quietDashboardRoutes,
} from './dashboard-mock-data';
import { WidgetCard } from './widget-card';

/** The widgets for who keeps the platform running, each with its figures. */
const MONITORING = WIDGETS.filter((w) => w.since !== undefined || w.id === 'triggers');

function Board({ period }: { period: DashboardPeriod }) {
  return (
    <Stack padding="comfortable">
      <ResourceProvider>
        <Grid cols={{ base: 1, lg: 2 }} gap="comfortable">
          {MONITORING.map((info) => (
            <WidgetCard key={info.id} widget={{ info, size: info.size }} period={period} />
          ))}
        </Grid>
      </ResourceProvider>
    </Stack>
  );
}

const meta: Meta<typeof Board> = {
  title: 'Dashboard/Monitoring widgets',
  component: Board,
  args: { period: '7d' },
  parameters: { layout: 'fullscreen', nextjs: { appDirectory: true } },
};

export default meta;
type Story = StoryObj<typeof Board>;

const answering = (routes: MockRoutes): Decorator[] => [
  (Story) => (
    <TooltipProvider>
      <PermissionsProvider>
        <Story />
      </PermissionsProvider>
    </TooltipProvider>
  ),
  mockApi({ ...sessionRoutes(), ...routes }),
];

/** Every figure answers with `make()`. */
const every = (make: () => unknown): MockRoutes =>
  Object.fromEntries(Object.keys(dashboardRoutes()).map((route) => [route, make]));

/** A busy week with one agent and one model in trouble. */
export const Figures: Story = { decorators: answering(dashboardRoutes()) };

/** By the hour, with hours in which no model was called. */
export const LastDay: Story = {
  args: { period: '24h' },
  decorators: answering(dashboardRoutes()),
};

export const NinetyDays: Story = {
  args: { period: '90d' },
  decorators: answering(dashboardRoutes()),
};

export const Phone: Story = { ...PHONE, decorators: answering(dashboardRoutes()) };

/** Nothing ran, waits or was called yet. */
export const Empty: Story = { decorators: answering(quietDashboardRoutes()) };

export const Loading: Story = { decorators: answering(every(() => new Promise(() => {}))) };

/** Each says what did not load, and none shows a zero for it. */
export const DidNotLoad: Story = { decorators: answering(failingDashboardRoutes()) };

/** The services refuse the person each figure. */
export const NoRight: Story = {
  decorators: answering(every(() => new Response('{"code":"forbidden"}', { status: 403 }))),
};

/** Before the host was read, and with the event log out of reach. */
export const NotKnown: Story = {
  decorators: answering({
    ...dashboardRoutes(),
    'GET /api/runtime-capacity': { data: { known: false, agents: [], containers: {} } },
    'GET /api/platform-health': {
      data: {
        checked_at: new Date().toISOString(),
        services: [
          { id: 'identity', status: 'up' },
          { id: 'policy', status: 'not_ready', latency_ms: 3 },
          { id: 'events', status: 'no_answer' },
        ],
        dependencies: [{ id: 'database', status: 'slow', latency_ms: 1900 }],
        event_relay: null,
      },
    },
  }),
};
