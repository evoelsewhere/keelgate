import type { Meta, StoryObj } from '@storybook/react';
import { RoutesTab } from './routes-tab';
import { ROUTE_REGISTRATIONS } from './policy-mock-data';
import { policyParameters, withPolicy } from './policy-story-setup';
import { PHONE, TABLET } from '@keelgate/components/story-viewports';

const meta: Meta<typeof RoutesTab> = {
  title: 'Pages/Policy/Routes',
  component: RoutesTab,
  parameters: { ...policyParameters('/policy/routes') },
  decorators: withPolicy(),
  args: { initialRegistrations: ROUTE_REGISTRATIONS, initialError: null },
};

export default meta;
type Story = StoryObj<typeof RoutesTab>;

export const Default: Story = {};

export const Empty: Story = {
  args: { initialRegistrations: [] },
};

export const LoadError: Story = {
  args: { initialRegistrations: [], initialError: 'policy-service unavailable (503)' },
};

/** At a phone's width (360 px): cards, stacked sections, full-width controls. */
export const Phone: Story = { ...PHONE };

/** At a tablet's width (768 px): the narrowest width with the sidebar rail and tables. */
export const Tablet: Story = { ...TABLET };
