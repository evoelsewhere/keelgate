import type { Meta, StoryObj } from '@storybook/react';
import { expect, userEvent, waitFor, within } from 'storybook/test';
import { dashboardPage, sessionRoutes } from '@keelgate/storybook/dashboard-frame';
import { ImagesPage } from './images-page';
import { IMAGE_LIST } from './images-mock-data';

const SCOPES = ['agents:environments:read', 'platform:sandbox-images:write'];

/** The sandbox images at /environments/images, with a mock check and save. */
const meta: Meta<typeof ImagesPage> = {
  title: 'Pages/Sandbox images',
  component: ImagesPage,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/environments/images' } },
  },
  decorators: [
    dashboardPage({
      ...sessionRoutes(SCOPES),
      'POST /api/agents/sandbox-images/check': {
        image: 'registry.acme.example/sandbox/go:1.26',
        digest: `sha256:${'e'.repeat(64)}`,
        base_version: '1.0.0',
      },
    }),
  ],
  args: { images: IMAGE_LIST, apiAuthoring: true, error: null },
};

export default meta;
type Story = StoryObj<typeof ImagesPage>;

export const Default: Story = {};

export const Empty: Story = { args: { images: [] } };

export const ManagedInFiles: Story = { args: { apiAuthoring: false } };

export const DidNotLoad: Story = {
  args: { images: [], error: 'The sandbox images could not be read.' },
};

/** The add dialog after a check that passed. */
export const AddChecked: Story = {
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    // The button is drawn anew once the session says that the person may add.
    const add = () => canvas.getByRole('button', { name: 'Add image' });
    await waitFor(() => expect(add()).toBeEnabled(), { timeout: 10_000 });
    await userEvent.click(add());
    const dialog = within(await within(document.body).findByRole('dialog'));
    await userEvent.type(
      dialog.getByLabelText('Image reference'),
      'registry.acme.example/sandbox/go:1.26',
    );
    await userEvent.click(dialog.getByRole('button', { name: 'Check' }));
    await dialog.findByText('This image can be used');
  },
};

export const Edit: Story = {
  play: async ({ canvasElement }) => {
    await userEvent.click(
      await within(canvasElement).findByRole('button', {
        name: 'Actions for payments-toolchain',
      }),
    );
    await userEvent.click(await within(document.body).findByRole('menuitem', { name: 'Edit' }));
  },
};
