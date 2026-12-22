import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { RolesTab } from './roles-tab';
import { AVAILABLE_SCOPES, ROLES, TENANT_ID } from './policy-mock-data';
import { clickWhenEnabled, policyParameters, withPolicy } from './policy-story-setup';
import { PHONE, TABLET } from '@keelgate/components/story-viewports';

/** OIDC role claims mapped to platform scopes: cards on a phone, cards or a list from a tablet up. */
const meta: Meta<typeof RolesTab> = {
  title: 'Pages/Policy/Roles',
  component: RolesTab,
  parameters: { ...policyParameters('/policy/roles') },
  decorators: withPolicy(),
  args: { initialRoles: ROLES, availableScopes: AVAILABLE_SCOPES, initialError: null },
};

export default meta;
type Story = StoryObj<typeof RolesTab>;

export const Default: Story = {};

/** A role whose name and scope list are far longer than its card. */
export const LongNames: Story = {
  args: {
    initialRoles: [
      ...ROLES,
      {
        id: 'rol_long',
        tenant_id: TENANT_ID,
        role: 'platform-engineering-on-call-escalation-reviewers-emea-and-apac',
        scopes: [
          'mcp:github-example-organization-engineering:repositories:contents:write',
          ...AVAILABLE_SCOPES,
        ],
        created_at: '2026-10-01T00:00:00Z',
      },
    ],
  },
};

export const Empty: Story = { args: { initialRoles: [] } };

export const LoadError: Story = {
  args: { initialRoles: [], initialError: 'Failed to load roles: policy-service unavailable.' },
};

/** The table view, from a tablet width up. */
export const ListView: Story = {
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByRole('button', { name: 'List view' }));
  },
};

/** The edit modal for a custom role: budget, cadence and pooling controls. */
export const EditRole: Story = {
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await clickWhenEnabled(() => canvas.getAllByRole('button', { name: 'Edit role' })[0]!);
  },
};

/** The create wizard opened from the header button. */
export const CreateWizard: Story = {
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await clickWhenEnabled(() => canvas.getByRole('button', { name: /create role/i }));
  },
};

/** At a phone's width (360 px): cards, stacked sections, full-width controls. */
export const Phone: Story = { ...PHONE };

/** At a tablet's width (768 px): the narrowest width with the sidebar rail and tables. */
export const Tablet: Story = { ...TABLET };
