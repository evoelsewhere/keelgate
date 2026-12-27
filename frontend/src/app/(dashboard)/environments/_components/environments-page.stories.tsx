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
  MOCK_SETUP_AGENTS,
  MOCK_SETUP_RESULTS,
  previewHandler,
} from './environments-mock-data';
import { MOCK_SIZE_REPORT, MOCK_SOFTWARE, UNKNOWN_SIZE_REPORT } from './software-mock-data';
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
    sizes: MOCK_SIZE_REPORT,
    software: MOCK_SOFTWARE,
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
const SETUP_ROUTES = {
  'GET /api/agents/environments/:id/setup': { data: MOCK_SETUP_RESULTS },
  'DELETE /api/agents/environments/:id/setup': () => new Response(null, { status: 204 }),
  'GET /api/agents/types': { data: MOCK_SETUP_AGENTS },
};
const readOnlySession = mockApi({ ...sessionRoutes(['agents:read']), ...SETUP_ROUTES });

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

/** Opens Custom on the Size step and types the given CPU value. */
async function customSize(canvasElement: HTMLElement, cpu: string) {
  const dialog = await openCreate(canvasElement);
  await onward(dialog, 3);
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

/** The create wizard on its Start step: the templates, blank and copy. */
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

/** Picks a template, which fills the image, software and size, and goes `times` steps on. */
async function fromTemplate(canvasElement: HTMLElement, name: string, times: number) {
  const dialog = await openCreate(canvasElement);
  await userEvent.click(dialog.getByRole('radio', { name }));
  await onward(dialog, times);
  return dialog;
}

/** The Software step with a template's choices and the summary beside them. */
export const CreateWizardSoftware: Story = {
  play: async ({ canvasElement }) => {
    await fromTemplate(canvasElement, 'Web app', 2);
  },
};

/** The Size step: the server's memory, the presets and each service's memory. */
export const CreateWizardSize: Story = {
  play: async ({ canvasElement }) => {
    await fromTemplate(canvasElement, 'Web app', 3);
  },
};

/** Before the server's figures are read. */
export const CreateWizardSizeUnknownServer: Story = {
  args: { sizes: UNKNOWN_SIZE_REPORT },
  play: async ({ canvasElement }) => {
    await fromTemplate(canvasElement, 'Go service', 3);
  },
};

/** The script and the plain variables. */
export const CreateWizardSetup: Story = {
  play: async ({ canvasElement }) => {
    const dialog = await fromTemplate(canvasElement, 'Go service', 5);
    await userEvent.type(dialog.getByLabelText('Setup script'), 'go mod download');
    await userEvent.click(dialog.getByRole('button', { name: 'Add variable' }));
    await userEvent.type(dialog.getByLabelText('Variable 1 name'), 'LOG_LEVEL');
    await userEvent.type(dialog.getByLabelText('Variable 1 value'), 'debug');
  },
};

/** A variable the API refuses, said at its row. */
export const CreateWizardRefusedVariable: Story = {
  decorators: [
    mockApi({
      ...sessionRoutes(),
      'POST /api/agents/types/effective-access': previewHandler,
      'POST /api/agents/environments': () =>
        new Response(
          JSON.stringify({
            message:
              'invalid environment: variable TOKEN looks like a key. A variable is not a secret: add the key as a connection',
          }),
          { status: 400 },
        ),
    }),
  ],
  play: async ({ canvasElement }) => {
    const dialog = await fromTemplate(canvasElement, 'Go service', 5);
    await userEvent.click(dialog.getByRole('button', { name: 'Add variable' }));
    await userEvent.type(dialog.getByLabelText('Variable 1 name'), 'TOKEN');
    await userEvent.type(dialog.getByLabelText('Variable 1 value'), 'x');
    await onward(dialog, 1);
    await userEvent.click(dialog.getByRole('button', { name: 'Create environment' }));
  },
};

/** A host that opens everything, said as a warning. */
export const CreateWizardAnyHost: Story = {
  args: { images: MANY_IMAGES_120 },
  play: async ({ canvasElement }) => {
    const dialog = await openCreate(canvasElement);
    await onward(dialog, 4);
    await userEvent.type(dialog.getByLabelText(/^Add a host/), '*{Enter}');
  },
};

/** A host that was typed and not added: Continue waits and says why. */
export const CreateWizardHostNotAdded: Story = {
  play: async ({ canvasElement }) => {
    const dialog = await openCreate(canvasElement);
    await onward(dialog, 4);
    await userEvent.type(dialog.getByLabelText(/^Add a host/), 'api.github.com');
  },
};

/** The last step: the name, then what the environment holds and opens. */
export const CreateWizardReview: Story = {
  play: async ({ canvasElement }) => {
    const dialog = await openCreate(canvasElement);
    await userEvent.click(dialog.getByRole('radio', { name: 'Web app' }));
    await userEvent.click(dialog.getByRole('button', { name: 'Go straight to Review' }));
  },
};

/** A new environment that opens nothing. */
export const CreateWizardReviewNothing: Story = {
  play: async ({ canvasElement }) => {
    await onward(await openCreate(canvasElement), 6);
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
    await onward(dialog, 6);
    await userEvent.click(dialog.getByRole('button', { name: 'Create environment' }));
  },
};

/** The Image step: the images, a few at a time. */
export const CreateWizardImage: Story = {
  args: { images: MANY_IMAGES_120 },
  play: async ({ canvasElement }) => {
    await onward(await openCreate(canvasElement), 1);
  },
};

export const CreateWizardCustomSize: Story = {
  play: ({ canvasElement }) => customSize(canvasElement, '4'),
};

export const CreateWizardCustomSizeError: Story = {
  play: ({ canvasElement }) => customSize(canvasElement, '16'),
};

/** The Image step when only keelgate-base is registered: a note replaces the images. */
export const CreateWizardOnlyBaseImage: Story = {
  args: { images: MOCK_IMAGES.filter((i) => i.name === 'keelgate-base') },
  play: async ({ canvasElement }) => {
    await onward(await openCreate(canvasElement), 1);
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
    await onward(dialog, 4);
    await expect(await dialog.findByRole('list', { name: 'Allowed hosts' })).toBeTruthy();
  },
};

/** The access step when the connections did not load: what is chosen stays, and nothing says there are none. */
export const EditWizardAccessWithoutConnections: Story = {
  ...EditWizardAccess,
  args: { connections: null },
};

/** The access step when a connection that was chosen has been deleted since. */
export const EditWizardAccessConnectionGone: Story = {
  args: { connections: MOCK_CATALOG.filter((c) => c.name !== 'slack-engineering') },
  play: async (ctx) => {
    await EditWizardAccess.play?.(ctx);
    const dialog = within(await within(document.body).findByRole('dialog'));
    (await dialog.findByText(/no longer exists/)).scrollIntoView({ block: 'center' });
  },
};

/** Update on an outdated environment opens its software. */
export const EditWizardOutdated: Story = {
  play: async ({ canvasElement }) => {
    await enabledButton(canvasElement, /New environment/);
    await userEvent.click(
      await within(canvasElement).findByRole('button', {
        name: 'Update software of Incident response',
      }),
    );
  },
};

/** The environment as text, with its software and what the agent is told. */
export const ViewSoftware: Story = {
  decorators: [readOnlySession],
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByLabelText('Open Code review'));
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

/** What runs used and what the setup script did, with clearing for a person who may. */
export const ViewUseAndSetup: Story = {
  decorators: [mockApi({ ...sessionRoutes(), ...SETUP_ROUTES })],
  play: async ({ canvasElement }) => {
    await userEvent.click(await enabledButton(canvasElement, 'Actions for Code review'));
    await userEvent.click(await within(document.body).findByRole('menuitem', { name: 'View' }));
  },
};

/** The Size step of an edit, with what recent runs used. */
export const EditWizardUsage: Story = {
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByLabelText('Open Code review'));
    const dialog = within(
      await within(document.body).findByRole('dialog', { name: 'Edit environment' }),
    );
    await onward(dialog, 3);
  },
};
