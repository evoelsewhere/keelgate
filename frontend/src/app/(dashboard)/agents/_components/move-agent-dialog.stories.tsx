import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { dashboardPage } from '@keelgate/storybook/dashboard-frame';
import {
  DESK,
  DESK_ACTIVITY,
  NO_ACTIVITY,
  SUPPORT,
  factoryRoutes,
  triggerOf,
} from '../../factories/_components/factories-mock-data';
import { MoveAgentDialog } from './move-agent-dialog';

/** Moves an agent to another factory, and says which triggers would then cross two. */
const meta: Meta<typeof MoveAgentDialog> = {
  title: 'Pages/Agents/Move to a factory',
  component: MoveAgentDialog,
  parameters: { layout: 'fullscreen', nextjs: { appDirectory: true } },
  args: {
    agent: { id: 'at-helper', name: 'Helper', identityMode: 'autonomous' },
    onClose: () => {},
    onMoved: () => {},
  },
};

export default meta;
type Story = StoryObj<typeof MoveAgentDialog>;

const DOCS = { ...SUPPORT, id: 'factory-docs', name: 'Docs', agents: [], triggers: [] };

export const Crossing: Story = {
  decorators: [
    dashboardPage(
      factoryRoutes(
        [
          [DESK, DESK_ACTIVITY()],
          [DOCS, NO_ACTIVITY(DOCS)],
          [SUPPORT, NO_ACTIVITY(SUPPORT)],
        ],
        { triggers: [triggerOf('any-comment', ['helper', 'writer'], { source: 'api' })] },
      ),
    ),
  ],
  play: async () => {
    const dialog = within(await within(document.body).findByRole('dialog'));
    await dialog.findByRole('option', { name: 'Docs' });
    await userEvent.selectOptions(dialog.getByRole('combobox'), 'Docs');
  },
};

/** The first factory is still to be made. */
export const NoOther: Story = { decorators: [dashboardPage(factoryRoutes([]))] };
