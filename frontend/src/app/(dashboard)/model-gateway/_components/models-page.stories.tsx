import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { dashboardPage } from '@keelgate/storybook/dashboard-frame';
import { ModelsTabShell } from './models-tab-shell';
import { MANY_MODEL_ROWS, MODEL_OBJECTS, MODEL_ROWS } from './model-mock-data';

/** The Models page: what each model can do, what it costs and the id to copy. */
const meta: Meta<typeof ModelsTabShell> = {
  title: 'Pages/Models',
  component: ModelsTabShell,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/model-gateway/models' } },
  },
  decorators: [
    dashboardPage({
      'GET /api/models': { object: 'list', data: MODEL_OBJECTS },
      'PUT /api/preferences': {},
    }),
  ],
};

export default meta;
type Story = StoryObj<typeof ModelsTabShell>;

/** Pins the first three models, which the Favourites filter then keeps. */
const pinFavourites: NonNullable<Story['play']> = async ({ canvasElement }) => {
  const hearts = await within(canvasElement).findAllByRole('button', { name: 'Add to favourites' });
  for (const heart of hearts.slice(0, 3)) await userEvent.click(heart);
};

export const Default: Story = {
  args: { initialModels: MODEL_ROWS, initialError: null },
  play: pinFavourites,
};

export const Empty: Story = {
  args: { initialModels: [], initialError: null },
};

export const Error: Story = {
  args: { initialModels: [], initialError: 'inference gateway returned 503' },
};

export const ManyModels: Story = {
  args: { initialModels: MANY_MODEL_ROWS, initialError: null },
};

/** Opens the dialog of the first model, on a table and on a phone alike. */
export const ModelDetail: Story = {
  args: { initialModels: MODEL_ROWS, initialError: null },
  play: async ({ canvasElement }) => {
    const [first] = await within(canvasElement).findAllByRole(
      window.matchMedia('(min-width: 1100px)').matches ? 'row' : 'button',
      { name: /^View details for/ },
    );
    if (first !== undefined) await userEvent.click(first);
  },
};

/** An identifier and a name far longer than their cells: both truncate, and the detail has them in full. */
export const LongIdentifiers: Story = {
  args: {
    initialModels: [
      {
        ...(MODEL_ROWS[0] as (typeof MODEL_ROWS)[number]),
        id: 'anthropic/claude-3-5-sonnet-20241022-v2-extended-context-with-an-extraordinarily-long-suffix',
        name: 'Claude 3.5 Sonnet (October 2024, extended context, EU regions only)',
      },
      ...MODEL_ROWS.slice(1, 4),
    ],
    initialError: null,
  },
};
