import type { Meta, StoryObj } from '@storybook/react';
import { Card, Stack } from '@keelgate/hades';
import { PHONE } from '@keelgate/components/story-viewports';
import { mockApi } from '@keelgate/storybook/mock-api';
import type { TicketTime } from '@keelgate/shared/api';
import { buildTickets } from './tickets-mock-data';
import {
  SCOPER,
  agentTime,
  buildFlagged,
  buildOneRun,
  buildTime,
  timeOf,
} from './ticket-time-mock-data';
import { TicketTimePart } from './ticket-time';

/** Where the time of an open ticket went, as it shows under the ticket's line. */
const meta: Meta<typeof TicketTimePart> = {
  title: 'Pages/Tickets/Time',
  component: TicketTimePart,
  args: { ticket: buildTickets()[0]! },
  decorators: [
    (Story) => (
      <Stack padding="comfortable">
        <Card>
          <Stack padding="comfortable">
            <Story />
          </Stack>
        </Card>
      </Stack>
    ),
  ],
  parameters: { layout: 'fullscreen' },
};

export default meta;
type Story = StoryObj<typeof TicketTimePart>;

const answers = (time: TicketTime) => [
  mockApi({ 'GET /api/agents/runs/tickets/:id/time': { data: time } }),
];

/** Three agents. One failed run was run again, which is not a new time for its agent. */
export const Normal: Story = { decorators: answers(buildTime()) };

/** No time between runs, so the bar has no part for it. */
export const OneRun: Story = { decorators: answers(buildOneRun()) };

/** An agent is at work, so the time counts until now. */
export const StillRunning: Story = {
  decorators: answers(
    buildTime({
      open: true,
      agents: [
        ...buildTime().agents,
        agentTime({ ...SCOPER, id: 'at-qa', name: 'QA' }, 1, 0, [0, 0, 3]),
      ],
    }),
  ),
};

/** Runs the viewer may not see are only said to exist. */
export const HiddenRuns: Story = { decorators: answers(buildFlagged({ others_hidden: true })) };

/** An agent came back again and again, and most of the time nothing was open. */
export const Flagged: Story = { decorators: answers(buildFlagged()) };

/** A run from which no events are left. */
export const NotKnown: Story = {
  decorators: answers(timeOf([0, 0, 2, 0, 40], 0, [agentTime(SCOPER, 1, 1, [0, 0, 2, 0, 40])])),
};

export const NotLoaded: Story = {
  decorators: [
    mockApi({
      'GET /api/agents/runs/tickets/:id/time': () =>
        new Response(JSON.stringify({ message: 'failed to read the time of the ticket' }), {
          status: 500,
        }),
    }),
  ],
};

export const Loading: Story = {
  decorators: [mockApi({ 'GET /api/agents/runs/tickets/:id/time': () => new Promise(() => {}) })],
};

export const FlaggedPhone: Story = { ...Flagged, ...PHONE };
