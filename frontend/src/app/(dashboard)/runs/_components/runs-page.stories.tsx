import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { dashboardPage } from '@keelgate/storybook/dashboard-frame';
import { mockEventSource } from '@keelgate/storybook/mock-event-source';
import { AGENT_TYPES } from '../../agents/_components/agents-mock-data';
import { RUN_CREATED } from '../_lib/runs-feed';
import { RunsPage } from './runs-page';
import {
  buildHandedOnRuns,
  buildQueuedRuns,
  buildRuns,
  buildRunsWithSenders,
  failingReloadRoutes,
  failingRunsRoutes,
  liveRunEvents,
  pendingRunsRoutes,
  resetOnce,
  runEvent,
  runsRoutes,
} from './runs-mock-data';
import { PHONE, TABLET } from '@keelgate/components/story-viewports';

/** The Runs tab: how many runs wait, run and failed, and every run the viewer can see, kept live. */
const meta: Meta<typeof RunsPage> = {
  title: 'Pages/Runs',
  component: RunsPage,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/runs' } },
  },
};

export default meta;
type Story = StoryObj<typeof RunsPage>;

const quiet = mockEventSource([]);

export const Default: Story = {
  decorators: [dashboardPage(runsRoutes(buildRuns())), quiet],
};

/**
 * Runs an integration's events started: a linked sender and one matched by email show as the
 * person, and two unmatched senders keep the trigger's mark.
 */
export const Senders: Story = {
  decorators: [dashboardPage(runsRoutes(buildRunsWithSenders())), quiet],
};

/** Agents went on with the work of some runs: each card and row names them in order. */
export const HandedOn: Story = {
  decorators: [dashboardPage(runsRoutes(buildHandedOnRuns())), quiet],
};

/** Queued runs say what they wait for: memory, a place at their agent, and the next try. */
export const Queued: Story = {
  decorators: [dashboardPage(runsRoutes(buildQueuedRuns())), quiet],
};

export const HandedOnPhone: Story = { ...HandedOn, parameters: PHONE };

const at = (query: Record<string, string>) => ({
  nextjs: { appDirectory: true, navigation: { pathname: '/runs', query } },
});

/** Opened from the dashboard: the runs of a week that ran out of memory. */
export const FailedForAReason: Story = {
  decorators: [dashboardPage(runsRoutes(buildRuns())), quiet],
  parameters: at({
    quick: 'failed',
    error: 'out_of_memory',
    ended_after: new Date(Date.now() - 7 * 86_400_000).toISOString(),
    ended_before: new Date().toISOString(),
  }),
};

/** Opened from the dashboard: the runs that failed in a week, without those stopped at a budget. */
export const FailedAlone: Story = {
  decorators: [dashboardPage(runsRoutes(buildRuns())), quiet],
  parameters: at({
    quick: 'failed',
    outcome: 'failed',
    ended_after: new Date(Date.now() - 7 * 86_400_000).toISOString(),
    ended_before: new Date().toISOString(),
  }),
};

/** Waiting is picked. */
export const WaitingFilter: Story = {
  decorators: [dashboardPage(runsRoutes(buildRuns())), quiet],
  parameters: at({ quick: 'waiting' }),
};

/**
 * Mine with Failed: the failed runs the signed-in person created, or that an integration's trigger
 * started for them.
 */
export const MineAndFailed: Story = {
  decorators: [dashboardPage(runsRoutes(buildRunsWithSenders())), quiet],
  parameters: at({ quick: 'failed', mine: 'true' }),
};

/** The run stats cannot be read: each count shows a dash and still filters. */
export const CountsUnavailable: Story = {
  decorators: [
    dashboardPage({
      ...runsRoutes(buildRuns()),
      'GET /api/agents/runs/stats': () => new Response(null, { status: 502 }),
    }),
    quiet,
  ],
};

/** Two pages of runs, with Newer and Older below the list. */
export const ManyRuns: Story = {
  decorators: [dashboardPage(runsRoutes(buildRuns({ runs: 80 }))), quiet],
};

export const Empty: Story = {
  decorators: [dashboardPage(runsRoutes([])), quiet],
};

export const LoadError: Story = {
  decorators: [dashboardPage(failingRunsRoutes(502)), quiet],
};

/** The agent list failed, so the Agent filter says so in place of its select. */
export const AgentsLoadError: Story = {
  decorators: [
    dashboardPage({
      ...runsRoutes(buildRuns()),
      'GET /api/agents/types': () => new Response(null, { status: 502 }),
    }),
    quiet,
  ],
};

/** A long agent name and a long title end in an ellipsis, with the full text as their tooltip. */
export const LongNames: Story = {
  decorators: [
    dashboardPage({
      ...runsRoutes(
        buildRuns().map((r, i) =>
          i === 0
            ? {
                ...r,
                summary:
                  'Implementing KEEL-318: paginate the audit log endpoint, add the cursor to the API reference and backfill the index without locking the table',
              }
            : r,
        ),
      ),
      'GET /api/agents/types': {
        data: AGENT_TYPES.map((a) =>
          a.id === 'at_coder'
            ? { ...a, name: 'Platform dependency upgrade and database migration coder' }
            : a,
        ),
      },
    }),
    quiet,
  ],
};

/** The Source select keeps the runs webhooks started. */
export const FilteredBySource: Story = {
  decorators: [dashboardPage(runsRoutes(buildRuns())), quiet],
  play: async ({ canvasElement }) => {
    await userEvent.selectOptions(
      await within(canvasElement).findByLabelText('Filter by source'),
      'webhook',
    );
  },
};

/** A search that matches nothing offers to clear the filters. */
export const NoMatches: Story = {
  decorators: [dashboardPage(runsRoutes(buildRuns())), quiet],
  play: async ({ canvasElement }) => {
    await userEvent.type(
      await within(canvasElement).findByPlaceholderText('Search runs…'),
      'no such run',
    );
  },
};

/** The stream resets and the reload fails: the loaded rows stay under the error. */
export const ReloadError: Story = {
  decorators: [dashboardPage(failingReloadRoutes(buildRuns())), mockEventSource(resetOnce(1500))],
};

export const Loading: Story = {
  decorators: [dashboardPage(pendingRunsRoutes), quiet],
};

/** The live stream drops: the list stays, and a line says that updates stopped. */
export const Reconnecting: Story = {
  decorators: [
    dashboardPage(runsRoutes(buildRuns())),
    mockEventSource([{ type: 'error', data: {}, delayMs: 1500 }]),
  ],
};

/** On the first page, a new run appears at the top, then starts and gets its title. */
export const LiveInsert: Story = {
  decorators: [dashboardPage(runsRoutes(buildRuns())), mockEventSource(liveRunEvents(1500))],
};

/** On a later page, new runs wait behind the bar and the rows stay where they are. */
export const NewRunsBar: Story = {
  decorators: [
    dashboardPage(runsRoutes(buildRuns({ runs: 80 }))),
    mockEventSource(() => {
      const [a, b] = buildRuns({ runs: 2 });
      return [
        runEvent({ ...a!, id: 'run_new0001' }, RUN_CREATED, 2000),
        runEvent({ ...b!, id: 'run_new0002' }, RUN_CREATED, 2200),
      ];
    }),
  ],
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByRole('button', { name: /Older/ }));
  },
};

/** The Runs page at a phone width. */
export const DefaultPhone: Story = {
  ...Default,
  ...PHONE,
  parameters: { ...Default.parameters, ...PHONE.parameters },
};

/** The Runs page at a tablet width. */
export const DefaultTablet: Story = {
  ...Default,
  ...TABLET,
  parameters: { ...Default.parameters, ...TABLET.parameters },
};
