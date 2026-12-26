import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import type { MockHandler } from '@keelgate/storybook/mock-api';
import { CODE_REVIEWER } from '../../_components/agents-mock-data';
import { rowFor, runRowsFor, runsFor, withRoutes } from './agent-detail-page-mock-data';
import { graderFleet } from './agent-grades-mock-data';
import { mockOverview } from './agent-overview-mock-data';
import { NOT_KEPT, RESTORED, VERSIONS, versionsOf } from './agent-versions-mock-data';
import { AgentDetailShell } from './agent-detail-shell';

/** The agent page's Versions tab: what its runs were started with, and the way back to a version. */
const meta: Meta<typeof AgentDetailShell> = {
  title: 'Pages/Agents/Detail/Versions',
  component: AgentDetailShell,
  parameters: {
    layout: 'fullscreen',
    nextjs: {
      appDirectory: true,
      navigation: { pathname: '/agents/code-reviewer', query: { tab: 'versions' } },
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

const withVersions = (answer: MockHandler) =>
  withRoutes(CODE_REVIEWER, mockOverview, runsFor(CODE_REVIEWER), graderFleet(), {
    'GET /api/agents/types/:id/configurations': answer,
    'POST /api/agents/types/:id/configurations/:digest/restore': RESTORED,
  });

export const Default: Story = { decorators: withVersions(versionsOf(VERSIONS)) };

/** The newest change opened: the instructions as a diff, then the skills added, removed and updated. */
export const WithDiff: Story = {
  ...Default,
  play: async ({ canvasElement }) => {
    const [first] = await within(canvasElement).findAllByRole('button', { name: /^Show changes/ });
    await userEvent.click(first!);
  },
};

/** The second change opened: a list of environments, by their names. */
export const WithLists: Story = {
  ...Default,
  play: async ({ canvasElement }) => {
    const all = await within(canvasElement).findAllByRole('button', { name: /^Show changes/ });
    await userEvent.click(all[1]!);
  },
};

/** Versions from before their content was kept say so and cannot be used again. */
export const ContentNotKept: Story = { decorators: withVersions(versionsOf(NOT_KEPT)) };

/** Nothing matches the agent as it is now: it was changed and no run has started since. */
export const ChangedSinceLastRun: Story = {
  decorators: withVersions(versionsOf(VERSIONS.map((v) => ({ ...v, in_use: false })))),
};

/** The question before a version comes back. */
export const Confirm: Story = {
  ...Default,
  play: async ({ canvasElement }) => {
    const all = await within(canvasElement).findAllByRole('button', { name: /^Use this version/ });
    await userEvent.click(all[1]!);
  },
};

/** After it: what came back, and what is still different. */
export const Restored: Story = {
  ...Default,
  play: async (ctx) => {
    await Confirm.play?.(ctx);
    const body = within(ctx.canvasElement.ownerDocument.body);
    await userEvent.click(await body.findByRole('button', { name: 'Use this version' }));
  },
};

/** An agent of a repository: its versions are shown, and it is changed there. */
export const ManagedInRepository: Story = {
  decorators: withVersions(versionsOf(VERSIONS, false)),
  args: {
    initialAgent: {
      ...rowFor(CODE_REVIEWER),
      declared: true,
      repository: 'github.com/example-org/agents',
    },
  },
};

/** A person who may read the agent and not change it. */
export const ReadOnly: Story = {
  decorators: withVersions(versionsOf(VERSIONS, false)),
  args: { initialAgent: { ...rowFor(CODE_REVIEWER), canEdit: false } },
};

export const Empty: Story = { decorators: withVersions(versionsOf([])) };

export const Loading: Story = { decorators: withVersions(() => new Promise(() => undefined)) };

export const NotLoaded: Story = {
  decorators: withVersions(() =>
    Response.json({ message: "failed to read the agent's versions" }, { status: 500 }),
  ),
};
