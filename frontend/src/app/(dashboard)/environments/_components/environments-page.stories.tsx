import type { Meta, StoryObj } from '@storybook/react';
import { expect, userEvent, waitFor, within } from 'storybook/test';
import { dashboardPage, sessionRoutes } from '@keelgate/storybook/dashboard-frame';
import { mockApi } from '@keelgate/storybook/mock-api';
import EnvironmentsLoading from '../loading';
import { EnvironmentsPage } from './environments-page';
import { MANY_IMAGES_120 } from './sandbox-images-mock-data';
import {
  MANY_ENVIRONMENTS,
  MOCK_CATALOG,
  MOCK_ENVIRONMENTS,
  MOCK_IMAGES,
  MOCK_SIZES,
  previewHandler,
} from './environments-mock-data';
import { PHONE, TABLET } from '@keelgate/components/story-viewports';

/** The environments list and its create/edit wizard, with mock environments and a mock preview endpoint. */
const meta: Meta<typeof EnvironmentsPage> = {
  title: 'Pages/Environments',
  component: EnvironmentsPage,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/environments' } },
  },
  decorators: [
    dashboardPage({
      'POST /api/agents/types/effective-access': previewHandler,
      'DELETE /api/agents/environments/:id': { ok: true },
    }),
  ],
  args: {
    rows: MOCK_ENVIRONMENTS,
    connections: MOCK_CATALOG,
    images: MOCK_IMAGES,
    sizes: MOCK_SIZES,
    error: null,
  },
};

export default meta;
type Story = StoryObj<typeof EnvironmentsPage>;

export const Default: Story = {};

export const Empty: Story = {
  args: { rows: [] },
};

export const Loading: Story = { render: () => <EnvironmentsLoading /> };

/** A wildcard, a long name and description, and an image that is not registered. */
export const Wildcard: Story = {
  args: {
    rows: MOCK_ENVIRONMENTS.map((env, i) =>
      i === 0
        ? { ...env, egressHosts: ['*'] }
        : i === 1
          ? {
              ...env,
              name: 'Code review for the payments and billing repositories',
              description:
                'Reviews every pull request on the payments and billing services before a person does.',
              sandboxImage: 'payments-toolchain-nightly',
            }
          : env,
    ),
  },
};

/** A person who may read environments and not change them. */
const readOnlySession = mockApi(sessionRoutes(['agents:read']));

export const ReadOnly: Story = { decorators: [readOnlySession] };

/** A row opens the environment as text for a person who may not change it. */
export const ReadOnlyOpened: Story = {
  decorators: [readOnlySession],
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByLabelText('Open Code review'));
    await expect(await within(document.body).findByRole('dialog')).toBeTruthy();
  },
};

export const ManagedInGit: Story = {
  args: {
    rows: MOCK_ENVIRONMENTS.map((env, i) =>
      i < 2 ? { ...env, declared: true, repository: 'example-org/platform-config' } : env,
    ),
  },
};

export const LoadError: Story = {
  args: {
    rows: [],
    connections: [],
    images: null,
    sizes: null,
    error: 'Failed to load environments: agents service unreachable (503).',
  },
};

export const Many: Story = {
  args: { rows: MANY_ENVIRONMENTS },
};

/** Search narrowed to environments that mention Slack; a long list has a search. */
export const Filtered: Story = {
  args: { rows: MANY_ENVIRONMENTS },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.type(await canvas.findByPlaceholderText('Search environments…'), 'slack');
  },
};

/** A write control once the session's permissions have arrived; until then it is disabled. */
const enabledButton = (canvasElement: HTMLElement, name: string | RegExp) =>
  waitFor(async () => {
    const button = within(canvasElement).getByRole('button', { name });
    await expect(button).toBeEnabled();
    return button;
  });

/** Presses a row once the session may write, so it opens the form and not the text. */
async function openRow(canvasElement: HTMLElement, name: string) {
  await enabledButton(canvasElement, /New environment/);
  await userEvent.click(await within(canvasElement).findByLabelText(`Open ${name}`));
}

/** Opens the create wizard and returns it. */
async function openCreate(canvasElement: HTMLElement) {
  await userEvent.click(await enabledButton(canvasElement, /New environment/));
  return within(await within(document.body).findByRole('dialog', { name: 'New environment' }));
}

/** Opens Custom on the Sandbox step and types the given CPU value. */
async function customSize(canvasElement: HTMLElement, cpu: string) {
  const dialog = await openCreate(canvasElement);
  await userEvent.click(dialog.getByRole('button', { name: 'Continue' }));
  await userEvent.click(dialog.getByRole('radio', { name: 'Custom' }));
  const input = dialog.getByLabelText(/^CPU/);
  await userEvent.clear(input);
  await userEvent.type(input, cpu);
}

/** Presses Continue `times` times. */
async function onward(dialog: ReturnType<typeof within>, times: number) {
  for (let i = 0; i < times; i += 1) {
    await userEvent.click(dialog.getByRole('button', { name: 'Continue' }));
  }
}

/** The create wizard on its Start step, from an image. */
export const CreateWizard: Story = {
  args: { images: MANY_IMAGES_120 },
  play: async ({ canvasElement }) => {
    await expect(await openCreate(canvasElement)).toBeTruthy();
  },
};

/** The environments that can be copied. */
export const CreateWizardCopy: Story = {
  args: { images: MANY_IMAGES_120 },
  play: async ({ canvasElement }) => {
    const dialog = await openCreate(canvasElement);
    await userEvent.click(dialog.getByRole('radio', { name: 'Copy an environment' }));
    await userEvent.click(dialog.getByRole('radio', { name: 'Code review' }));
  },
};

/** A host that opens everything, said as a warning. */
export const CreateWizardAnyHost: Story = {
  args: { images: MANY_IMAGES_120 },
  play: async ({ canvasElement }) => {
    const dialog = await openCreate(canvasElement);
    await onward(dialog, 2);
    await userEvent.type(dialog.getByLabelText(/^Add a host/), '*{Enter}');
  },
};

/** The last step: the name, then what the environment opens. */
export const CreateWizardReview: Story = {
  args: { images: MANY_IMAGES_120 },
  play: async ({ canvasElement }) => {
    const dialog = await openCreate(canvasElement);
    await userEvent.click(dialog.getByRole('radio', { name: 'Copy an environment' }));
    await userEvent.click(dialog.getByRole('radio', { name: 'Code review' }));
    await onward(dialog, 3);
  },
};

/** A new environment that opens nothing. */
export const CreateWizardReviewNothing: Story = {
  play: async ({ canvasElement }) => {
    await onward(await openCreate(canvasElement), 3);
  },
};

/** The platform refuses the save: the reason shows on the step that owns it. */
export const CreateWizardRefused: Story = {
  decorators: [
    mockApi({
      ...sessionRoutes(),
      'POST /api/agents/types/effective-access': previewHandler,
      'POST /api/agents/environments': () =>
        new Response(
          JSON.stringify({ message: 'environment slug already taken for this tenant' }),
          { status: 409 },
        ),
    }),
  ],
  play: async ({ canvasElement }) => {
    const dialog = await openCreate(canvasElement);
    await onward(dialog, 3);
    await userEvent.click(dialog.getByRole('button', { name: 'Create environment' }));
  },
};

/** The Sandbox step: the images, a few at a time, and the sizes. */
export const CreateWizardSandbox: Story = {
  args: { images: MANY_IMAGES_120 },
  play: async ({ canvasElement }) => {
    const dialog = await openCreate(canvasElement);
    await userEvent.click(dialog.getByRole('button', { name: 'Continue' }));
  },
};

export const CreateWizardCustomSize: Story = {
  args: { images: MANY_IMAGES_120 },
  play: ({ canvasElement }) => customSize(canvasElement, '4'),
};

export const CreateWizardCustomSizeError: Story = {
  args: { images: MANY_IMAGES_120 },
  play: ({ canvasElement }) => customSize(canvasElement, '12'),
};

/** The Sandbox step when only keelgate-base is registered: a note replaces the images. */
export const CreateWizardOnlyBaseImage: Story = {
  args: { images: MOCK_IMAGES.filter((i) => i.name === 'keelgate-base') },
  play: async ({ canvasElement }) => {
    const dialog = await openCreate(canvasElement);
    await userEvent.click(dialog.getByRole('button', { name: 'Continue' }));
  },
};

/** The edit wizard on its Identity step, with the slug locked. */
export const EditWizard: Story = {
  args: { images: MANY_IMAGES_120 },
  play: async ({ canvasElement }) => {
    await openRow(canvasElement, 'Code review');
    await expect(
      await within(document.body).findByRole('dialog', { name: 'Edit environment' }),
    ).toBeTruthy();
  },
};

/** The edit wizard on its access step. */
export const EditWizardAccess: Story = {
  play: async ({ canvasElement }) => {
    await openRow(canvasElement, 'Code review');
    const dialog = within(
      await within(document.body).findByRole('dialog', { name: 'Edit environment' }),
    );
    await userEvent.click(dialog.getByRole('button', { name: 'Continue' }));
    await userEvent.click(dialog.getByRole('button', { name: 'Continue' }));
    await expect(await dialog.findByRole('list', { name: 'Allowed hosts' })).toBeTruthy();
  },
};

/** Chooses Delete in a row's menu and returns the confirmation. */
async function askToDelete(canvasElement: HTMLElement, name: string) {
  await enabledButton(canvasElement, /New environment/);
  await userEvent.click(
    await within(canvasElement).findByRole('button', { name: `Actions for ${name}` }),
  );
  const body = within(document.body);
  await userEvent.click(await body.findByRole('menuitem', { name: 'Delete' }));
  return within(await body.findByRole('dialog'));
}

/** The delete confirmation. */
export const DeleteConfirmOpen: Story = {
  play: async ({ canvasElement }) => {
    await askToDelete(canvasElement, 'Incident response');
  },
};

/** The platform refuses because agents use the environment: the dialog stays and says so. */
export const DeleteRefused: Story = {
  decorators: [
    mockApi({
      ...sessionRoutes(),
      'DELETE /api/agents/environments/:id': () =>
        new Response(JSON.stringify({ message: 'environment is in use' }), { status: 409 }),
    }),
  ],
  play: async ({ canvasElement }) => {
    const dialog = await askToDelete(canvasElement, 'Incident response');
    await userEvent.click(dialog.getByRole('button', { name: 'Delete environment' }));
  },
};

/** The Environments page at a phone width. */
export const DefaultPhone: Story = {
  ...Default,
  ...PHONE,
  parameters: { ...Default.parameters, ...PHONE.parameters },
};

/** The Environments page at a tablet width. */
export const DefaultTablet: Story = {
  ...Default,
  ...TABLET,
  parameters: { ...Default.parameters, ...TABLET.parameters },
};
