import type { Meta, StoryObj } from '@storybook/react';
import { CreateGrantWizard } from './create-grant-wizard';
import { AVAILABLE_SCOPES } from './policy-mock-data';
import { PHONE } from '@keelgate/components/story-viewports';
import { StaticPermissionsProvider } from '../../_components/permissions-provider';

/**
 * The human-only create wizard: user, scopes, an optional budget, review, then a confirmation. It
 * offers no other principal type.
 */
const meta: Meta<typeof CreateGrantWizard> = {
  title: 'Pages/Policy/Create grant wizard',
  component: CreateGrantWizard,
  parameters: { layout: 'fullscreen' },
  decorators: [
    (Story) => (
      <StaticPermissionsProvider scopes={['platform:grants:write', 'platform:budgets:write']}>
        <Story />
      </StaticPermissionsProvider>
    ),
  ],
  args: { availableScopes: AVAILABLE_SCOPES, onClose: () => undefined, onCreated: () => undefined },
};

export default meta;
type Story = StoryObj<typeof CreateGrantWizard>;

export const Default: Story = {};

/** At a phone's width (360 px): the rail becomes a stepper and the step is a single column. */
export const Phone: Story = { ...PHONE };
