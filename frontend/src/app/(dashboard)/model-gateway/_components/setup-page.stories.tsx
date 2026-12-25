import type { Meta, StoryObj } from '@storybook/react';
import { fn, userEvent, within } from 'storybook/test';
import { dashboardPage } from '@keelgate/storybook/dashboard-frame';
import SetupLoading from '../setup/loading';
import { CREATED_PAT, SETUP_MODELS, SETUP_SCOPES } from './gateway-mock-data';
import { SetupTab } from './setup-tab';

/** Setup in three steps: choose a tool, run its command, see the first request arrive. */
const meta: Meta<typeof SetupTab> = {
  title: 'Pages/Models/Setup',
  component: SetupTab,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/model-gateway/setup' } },
  },
  args: {
    scopes: SETUP_SCOPES,
    models: SETUP_MODELS,
    create: fn(async () => ({ ok: true as const, pat: CREATED_PAT })),
  },
  decorators: [dashboardPage()],
};

export default meta;
type Story = StoryObj<typeof SetupTab>;

export const Default: Story = {};

export const CodexCli: Story = { args: { initialTool: 'codex' } };

export const OpenCode: Story = { args: { initialTool: 'opencode' } };
export const Evo: Story = { args: { initialTool: 'evo' } };

/** VS Code has no command, so the page opens on the files to edit. */
export const VsCode: Story = { args: { initialTool: 'vscode' } };

/** The key exists: the command shows once, and the page waits for its first request. */
export const CommandShown: Story = {
  play: async ({ canvasElement }) => {
    await userEvent.click(
      within(canvasElement).getByRole('button', { name: 'Create key and show the command' }),
    );
  },
};

/** A model that takes no effort: the page says nothing about it. */
export const ModelWithoutEffort: Story = {
  args: { models: SETUP_MODELS.map((m) => ({ ...m, efforts: [] })) },
};

export const MissingScope: Story = { args: { scopes: ['inference:invoke'] } };

export const NoModelForTool: Story = { args: { models: [] } };

/** The person holds nothing they could give a key. */
export const NoPermissions: Story = { args: { scopes: [] } };

export const PermissionsNotLoaded: Story = { args: { scopes: null } };

export const Loading: Story = { render: () => <SetupLoading /> };
