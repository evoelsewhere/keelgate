import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { RunTriggerModal } from './run-trigger-modal';
import { TRIGGERS } from './triggers-mock-data';
import type { TriggerRow } from '../_types';

/** The form a manual trigger publishes, opened from "Run now". */
const meta: Meta<typeof RunTriggerModal> = {
  title: 'Pages/Triggers/Run trigger modal',
  component: RunTriggerModal,
  parameters: { layout: 'fullscreen' },
};

export default meta;
type Story = StoryObj<typeof RunTriggerModal>;

const releaseNotes: TriggerRow | undefined = TRIGGERS.find((t) => t.name === 'draft-release-notes');
if (releaseNotes === undefined) throw new Error('mock data has no draft-release-notes trigger');

/** A text field with a default, a required choice and a boolean. */
export const Default: Story = {
  args: {
    trigger: releaseNotes,
    onClose: () => undefined,
    onFire: () => Promise.resolve(null),
  },
};

/** The service refused the fire: the error shows above the form once Run agent is pressed. */
export const FireFails: Story = {
  play: async () => {
    const body = within(document.body);
    await userEvent.selectOptions(await body.findByLabelText(/Audience/), 'internal');
    await userEvent.click(await body.findByRole('button', { name: 'Run agent' }));
  },
  args: {
    trigger: releaseNotes,
    onClose: () => undefined,
    onFire: () => Promise.resolve('The agent is at its limit of parallel runs.'),
  },
};
