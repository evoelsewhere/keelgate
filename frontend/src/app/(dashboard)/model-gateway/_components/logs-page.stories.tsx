import type { Meta, StoryObj } from '@storybook/react';
import { expect, userEvent, waitFor, within } from 'storybook/test';
import { dashboardPage } from '@keelgate/storybook/dashboard-frame';
import type { MockRoutes } from '@keelgate/storybook/mock-api';
import LogsLoading from '../logs/loading';
import { chosenResults } from './log-words';
import { LogsTabShell } from './logs-tab-shell';
import {
  FAILED_LOG_RECORD,
  KEY_IDS,
  LOG_AGENTS,
  LOG_RECORDS,
  MANY_LOG_RECORDS,
  PATS,
} from './gateway-mock-data';

/** Answers the client-side refetch the logs tab makes when a filter or Refresh changes. */
const usageRoutes: MockRoutes = {
  'GET /api/usage': ({ url }: { url: URL }) => {
    const key = url.searchParams.get('key');
    const agent = url.searchParams.get('agent');
    const results = chosenResults(url.searchParams.get('status') ?? '');
    const records = LOG_RECORDS.filter(
      (r) =>
        (!key || r.token_id === key) &&
        (!agent || r.agent_slug === agent) &&
        (results.size === 0 || results.has(r.status)),
    );
    return { records, hasNextPage: false, nextCursor: null, scope: 'tenant', pats: PATS };
  },
};

/** The request log: one line per request, and a dialog with the rest. */
const meta: Meta<typeof LogsTabShell> = {
  title: 'Pages/Models/Logs',
  component: LogsTabShell,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/model-gateway/logs' } },
  },
  decorators: [dashboardPage(usageRoutes)],
};

export default meta;
type Story = StoryObj<typeof LogsTabShell>;

const populated = {
  initialRecords: LOG_RECORDS,
  initialHasNextPage: false,
  initialNextCursor: null,
  initialPats: PATS,
  initialError: null,
  initialScope: 'tenant' as const,
  agents: LOG_AGENTS,
};

/** A person who may read the tenant's usage: every request, by agent. */
export const Default: Story = { args: populated };

/** Anyone else: their own requests, and the page says so. */
export const OwnRequests: Story = {
  args: {
    ...populated,
    initialScope: 'personal',
    initialRecords: LOG_RECORDS.filter((r) => !r.agent_slug),
  },
};

/** The requests of one agent. */
export const FilteredToAgent: Story = {
  args: {
    ...populated,
    selectedAgent: 'coder',
    initialRecords: LOG_RECORDS.filter((r) => r.agent_slug === 'coder'),
  },
};

export const Empty: Story = {
  args: { ...populated, initialRecords: [] },
};

export const LoadFailed: Story = {
  args: {
    ...populated,
    initialRecords: [],
    initialError: 'Failed to reach inference gateway',
  },
};

/** Fifty rows with a next page, to see the table scroll and the pager. */
export const ManyRequests: Story = {
  args: {
    ...populated,
    initialRecords: MANY_LOG_RECORDS,
    initialHasNextPage: true,
    initialNextCursor: 'cur_9f2a41',
  },
};

/** Opens a request by pressing its row, and waits until the dialog is up. */
const openRequest =
  (id: string) =>
  async ({ canvasElement }: { canvasElement: HTMLElement }) => {
    const canvas = within(canvasElement);
    const body = within(canvasElement.ownerDocument.body);
    await waitFor(async () => {
      if (!body.queryByRole('dialog')) {
        await userEvent.click(canvas.getByLabelText(`View request ${id}`));
      }
      await expect(body.getByRole('dialog')).toBeVisible();
    });
  };

export const FailedRequestDetail: Story = {
  args: populated,
  play: openRequest(FAILED_LOG_RECORD.id),
};

export const SuccessRequestDetail: Story = {
  args: populated,
  play: openRequest(LOG_RECORDS[0]!.id),
};

/** No failure on the loaded page: "Failed" asks the gateway, which finds those of older pages. */
export const FailedOnly: Story = {
  args: {
    ...populated,
    initialRecords: LOG_RECORDS.filter((r) => r.status === 'success'),
    initialHasNextPage: true,
    initialNextCursor: 'cur_9f2a41',
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByRole('button', { name: /^Failed/ }));
  },
};

/** Deep link from the API keys page: logs for one key. */
export const FilteredToKey: Story = {
  args: {
    ...populated,
    selectedKeyId: KEY_IDS.codeReviewer,
    initialRecords: LOG_RECORDS.filter((r) => r.token_id === KEY_IDS.codeReviewer),
  },
};

/** A model and a key name of 28 characters, and one far longer. */
export const LongNames: Story = {
  args: {
    ...populated,
    initialPats: [{ ...PATS[0]!, name: 'platform-code-review-bot-eu1' }, ...PATS.slice(1)],
    initialRecords: [
      { ...LOG_RECORDS[0]!, virtual_model_id: 'anthropic/claude-sonnet-4-6x' },
      {
        ...LOG_RECORDS[1]!,
        virtual_model_id: 'anthropic/claude-3-5-sonnet-20241022-v2-extended-context-long-suffix',
      },
      ...LOG_RECORDS.slice(2, 5),
    ],
  },
};

export const Loading: Story = { render: () => <LogsLoading /> };
