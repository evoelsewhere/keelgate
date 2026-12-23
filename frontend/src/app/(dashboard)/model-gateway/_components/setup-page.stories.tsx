import type { Meta, StoryObj } from '@storybook/react';
import { fn } from 'storybook/test';
import { dashboardPage } from '@keelgate/storybook/dashboard-frame';
import SetupLoading from '../setup/loading';
import { CREATED_PAT, PATS } from './gateway-mock-data';
import { SetupTab } from './setup-tab';

const SCOPES = [...new Set(PATS.flatMap((pat) => pat.scopes))];

/** Setup in three steps: make a key, point a coding tool at the gateway, check the logs. */
const meta: Meta<typeof SetupTab> = {
  title: 'Pages/Models/Setup',
  component: SetupTab,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/model-gateway/setup' } },
  },
  args: { scopes: SCOPES, create: fn(async () => ({ ok: true as const, pat: CREATED_PAT })) },
  decorators: [dashboardPage()],
};

export default meta;
type Story = StoryObj<typeof SetupTab>;

export const Default: Story = {};

export const CodexCli: Story = { args: { initialTool: 'codex' } };

export const OpenCode: Story = { args: { initialTool: 'opencode' } };

export const VsCode: Story = { args: { initialTool: 'vscode' } };

/** The person holds nothing they could give a key. */
export const NoPermissions: Story = { args: { scopes: [] } };

export const PermissionsNotLoaded: Story = { args: { scopes: null } };

export const Loading: Story = { render: () => <SetupLoading /> };
