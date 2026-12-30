import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import type { MockRoutes } from '@keelgate/storybook/mock-api';
import type { Memory } from '@keelgate/shared/api';
import { CODE_REVIEWER } from '../../agents/_components/agents-mock-data';
import {
  rowFor,
  runRowsFor,
  runsFor,
  withRoutes,
} from '../../agents/[slug]/_components/agent-detail-page-mock-data';
import { graderFleet } from '../../agents/[slug]/_components/agent-grades-mock-data';
import { mockOverview } from '../../agents/[slug]/_components/agent-overview-mock-data';
import { AgentDetailShell } from '../../agents/[slug]/_components/agent-detail-shell';
import {
  ADVISED,
  ALL_MEMORIES,
  DISTANCE,
  ENDED,
  IN_USE,
  OF_RUNS,
  MANY,
  MERGED,
  OUTSIDE,
  PROPOSED,
  RETIRED,
  UNDECIDED,
  WAITING_OWNERS,
  WRONG,
  listOf,
  waitingOf,
} from './memory-mock-data';

/** The agent page's Memory tab: what waits for a person, what runs start with, and what is retired. */
const meta: Meta<typeof AgentDetailShell> = {
  title: 'Pages/Agents/Detail/Memory',
  component: AgentDetailShell,
  parameters: {
    layout: 'fullscreen',
    nextjs: {
      appDirectory: true,
      navigation: { pathname: '/agents/code-reviewer', query: { tab: 'memory' } },
    },
  },
  args: {
    initialAgent: rowFor(CODE_REVIEWER),
    initialRuns: runRowsFor(CODE_REVIEWER),
    initialNextCursor: null,
    initialError: null,
    initialStatus: 'success',
    initialOverview: mockOverview(CODE_REVIEWER.slug, '7d'),
  },
};

export default meta;
type Story = StoryObj<typeof AgentDetailShell>;

const withMemories = (routes: MockRoutes) =>
  withRoutes(CODE_REVIEWER, mockOverview, runsFor(CODE_REVIEWER), graderFleet(), routes);

const showing = (memories: Memory[], canWrite = true): Story => ({
  decorators: withMemories({ 'GET /api/agents/memories': listOf(memories, canWrite) }),
});

const press =
  (name: RegExp): NonNullable<Story['play']> =>
  async ({ canvasElement }) => {
    const [button] = await within(canvasElement).findAllByRole('button', { name });
    await userEvent.click(button!);
  };

/** Every kind at once, in the order of the page. */
export const Default: Story = showing(ALL_MEMORIES);

/** Two proposals; the second is from a run that somebody outside started. */
export const Proposals: Story = showing([PROPOSED, OUTSIDE]);

/** Nobody decided on the last one within 30 days: it can be read and rejected, and not accepted. */
export const NotDecided: Story = {
  decorators: withMemories({
    'GET /api/agents/memories': listOf([PROPOSED, ...IN_USE, UNDECIDED]),
    'GET /api/agents/memories/waiting': waitingOf(WAITING_OWNERS),
  }),
};

export const InUse: Story = showing(IN_USE);

/** What runs wrote and nobody approved: one in use, one that runs called wrong, and one that made room. */
export const OfRuns: Story = {
  ...showing([...IN_USE, ...OF_RUNS]),
  play: press(/^Retired and rejected/),
};

/** More than a run starts with: the last two say so. */
export const TooManyToStartWith: Story = showing(MANY);

/** Runs said that one is wrong, with their reasons. */
export const WrongReports: Story = showing([WRONG]);

/** The nightly tidying suggests one text for two memories, and to retire a third. */
export const Suggested: Story = showing([MERGED, IN_USE[0]!, DISTANCE, ADVISED]);

/** A person retired one of the two memories that the suggestion was written from. */
export const SuggestedOverARetiredOne: Story = showing([
  MERGED,
  IN_USE[0]!,
  { ...DISTANCE, state: 'retired', decided_by: 'Dana Whitfield' },
]);

/** A rejected suggestion: to restore it retires the two that it stands for. */
export const RejectedSuggestion: Story = {
  ...showing([IN_USE[0]!, DISTANCE, { ...MERGED, state: 'rejected', decided_by: 'Sam Lee' }]),
  play: press(/^Retired and rejected/),
};

/** Its time is up: no run gets it until somebody says that it is still true. */
export const Ended: Story = showing([ENDED]);

/** The retired and the rejected ones, opened. */
export const Retired: Story = {
  ...showing([...IN_USE, ...RETIRED]),
  play: press(/^Retired and rejected/),
};

/** A person who may read the agent and not change it. */
export const ReadOnly: Story = showing(ALL_MEMORIES, false);

export const Empty: Story = showing([]);

export const Loading: Story = {
  decorators: withMemories({ 'GET /api/agents/memories': () => new Promise(() => undefined) }),
};

export const NotLoaded: Story = {
  decorators: withMemories({
    'GET /api/agents/memories': () =>
      Response.json({ message: 'the memories are not available right now' }, { status: 500 }),
  }),
};

/** The form of a new memory. */
export const Add: Story = { ...showing(IN_USE), play: press(/^Add$/) };

/** The form of a proposal from outside, with its warning. */
export const EditAndAccept: Story = { ...showing([OUTSIDE]), play: press(/^Edit and accept/) };

/** Somebody else changed the memory while the form was open: what was typed is kept. */
export const Conflict: Story = {
  decorators: (() => {
    let changed = false;
    return withMemories({
      'GET /api/agents/memories': () =>
        listOf([
          changed
            ? { ...IN_USE[0]!, version: 2, text: 'Route.Length returns metres since version 3.' }
            : IN_USE[0]!,
        ]),
      'PATCH /api/agents/memories/:id': () => {
        changed = true;
        return Response.json(
          {
            code: 'conflict',
            message: 'the memory changed since it was read; reload it and try again',
          },
          { status: 409 },
        );
      },
    });
  })(),
  play: async (ctx) => {
    await press(/^Edit:/)(ctx);
    const dialog = within(await within(ctx.canvasElement.ownerDocument.body).findByRole('dialog'));
    await userEvent.type(dialog.getByLabelText('What runs should know'), ' Check the caller.');
    await userEvent.click(dialog.getByRole('button', { name: 'Save changes' }));
  },
};
