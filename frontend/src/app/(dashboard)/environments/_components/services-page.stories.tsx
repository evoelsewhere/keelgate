import type { Meta, StoryObj } from '@storybook/react';
import { expect, userEvent, waitFor, within } from 'storybook/test';
import { dashboardPage, sessionRoutes } from '@keelgate/storybook/dashboard-frame';
import { ServicesPage } from './services-page';
import { SERVICE_LIST } from './services-mock-data';

const SCOPES = ['agents:environments:read', 'platform:sandbox-images:write'];

/** The team's own services at /environments/services, with a mock check. */
const meta: Meta<typeof ServicesPage> = {
  title: 'Pages/Your services',
  component: ServicesPage,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/environments/services' } },
  },
  decorators: [
    dashboardPage({
      ...sessionRoutes(SCOPES),
      'POST /api/agents/sandbox-service-check': {
        image: 'registry.acme.example/team/queue:4.2',
        digest: `sha256:${'e'.repeat(64)}`,
        user: '1001',
        ports: [5672, 15672],
        volumes: ['/var/lib/queue'],
      },
    }),
  ],
  args: { services: SERVICE_LIST, apiAuthoring: true, error: null },
};

export default meta;
type Story = StoryObj<typeof ServicesPage>;

export const Default: Story = {};

export const Empty: Story = { args: { services: [] } };

export const ManagedInFiles: Story = { args: { apiAuthoring: false } };

export const DidNotLoad: Story = {
  args: { services: [], error: 'Your services could not be read.' },
};

const openAdd = async (canvasElement: HTMLElement) => {
  const add = () => within(canvasElement).getByRole('button', { name: 'Add service' });
  await waitFor(() => expect(add()).toBeEnabled(), { timeout: 10_000 });
  await userEvent.click(add());
  return within(await within(document.body).findByRole('dialog'));
};

/** The add dialog before its image was read. */
export const AddStart: Story = {
  play: async ({ canvasElement }) => {
    await openAdd(canvasElement);
  },
};

/** The add dialog after a check that passed. */
export const AddChecked: Story = {
  play: async ({ canvasElement }) => {
    const dialog = await openAdd(canvasElement);
    await userEvent.type(
      dialog.getByLabelText('Image reference'),
      'registry.acme.example/team/queue:4.2',
    );
    await userEvent.click(dialog.getByRole('button', { name: 'Check' }));
    await dialog.findByText(/The image can be read/);
  },
};

export const EditAdvanced: Story = {
  play: async ({ canvasElement }) => {
    await userEvent.click(
      await within(canvasElement).findByRole('button', { name: 'Actions for billing-stub' }),
    );
    await userEvent.click(await within(document.body).findByRole('menuitem', { name: 'Edit' }));
    const dialog = within(await within(document.body).findByRole('dialog'));
    await userEvent.click(dialog.getByRole('button', { name: 'Advanced' }));
  },
};
