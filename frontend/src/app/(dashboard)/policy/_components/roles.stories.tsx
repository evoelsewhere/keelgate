import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { dashboardPage, sessionRoutes } from '@keelgate/storybook/dashboard-frame';
import { mockApi } from '@keelgate/storybook/mock-api';
import { PHONE, TABLET } from '@keelgate/components/story-viewports';
import { RolesTab } from './roles-tab';
import RolesLoading from '../roles/loading';
import PolicyLayout from '../overview/layout';
import { AVAILABLE_SCOPES, POLICY_WRITE_SCOPES, ROLES, TENANT_ID } from './policy-mock-data';
import { clickWhenEnabled, policyParameters } from './policy-story-setup';
import type { RoleEntry } from '../_types';

const LONG_NAME = 'platform-engineering-on-call-escalation-reviewers-emea-and-apac';

/** A role whose name and scope list are far longer than any column, and one declared in git. */
const LONG: RoleEntry[] = [
  ...ROLES,
  {
    id: 'rol_long',
    tenant_id: TENANT_ID,
    role: LONG_NAME,
    scopes: [
      'mcp:github-example-organization-engineering:repositories:contents:write',
      ...AVAILABLE_SCOPES,
    ],
    budget: { limit_usd: 12500, reset_cadence: 'monthly', pooled: true },
    created_at: '2026-10-01T00:00:00Z',
  },
  {
    id: 'rol_declared',
    tenant_id: TENANT_ID,
    role: 'release-managers',
    scopes: ['agents:read', 'triggers:read'],
    source: 'declared',
    repository: 'github.com/example-org/platform-configuration',
    created_at: '2026-10-01T00:00:00Z',
  },
];

/** A story’s own answer about the session, in place of the one the page around it gives. */
const signedInWith = (scopes: string[]) => [mockApi(sessionRoutes(scopes))];

/** The roles of a tenant: a table from 1100 px, rows below it. */
const meta: Meta<typeof RolesTab> = {
  title: 'Pages/Policy/Roles',
  component: RolesTab,
  parameters: { ...policyParameters('/policy/roles') },
  decorators: [
    dashboardPage(sessionRoutes([...POLICY_WRITE_SCOPES, 'platform:budgets:write']), PolicyLayout),
  ],
  args: { initialRoles: ROLES, availableScopes: AVAILABLE_SCOPES, initialError: null },
};

export default meta;
type Story = StoryObj<typeof RolesTab>;

type Canvas = ReturnType<typeof within>;

/** Opens a role from its row, whether the page shows a table or rows. */
async function openRole(canvas: Canvas, name: string) {
  const row = () =>
    canvas.queryByRole('row', { name: `Open role ${name}` }) ??
    canvas.getByRole('button', { name: `Open role ${name}` });
  await clickWhenEnabled(row);
}

/** The buttons of the open dialog, which is outside the canvas. */
const dialog = () => within(within(document.body).getByRole('dialog'));

async function editRole(canvas: Canvas, name: string) {
  await openRole(canvas, name);
  await clickWhenEnabled(() => dialog().getByRole('button', { name: 'Edit' }));
}

export const Default: Story = {};

export const LongNames: Story = { args: { initialRoles: LONG } };

export const CardView: Story = {
  args: { initialRoles: LONG },
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByRole('button', { name: 'Card view' }));
  },
};

export const Loading: Story = { render: () => <RolesLoading /> };

export const Empty: Story = { args: { initialRoles: [] } };

export const LoadError: Story = {
  args: { initialRoles: [], initialError: 'The policy service did not answer.' },
};

/** Without platform:roles:write: the actions stay, disabled and explained. */
export const ReadOnly: Story = {
  decorators: signedInWith(['platform:grants:read', 'platform:roles:read']),
};

/** A reserved role opened: why it cannot change, and every scope by resource. */
export const ReservedRole: Story = {
  play: async ({ canvasElement }) => {
    await openRole(within(canvasElement), 'platform-admin');
  },
};

/** A role declared in git names its repository. */
export const DeclaredRole: Story = {
  args: { initialRoles: LONG },
  play: async ({ canvasElement }) => {
    await openRole(within(canvasElement), 'release-managers');
  },
};

export const LongRole: Story = {
  args: { initialRoles: LONG },
  play: async ({ canvasElement }) => {
    await openRole(within(canvasElement), LONG_NAME);
  },
};

export const EditRole: Story = {
  args: { initialRoles: LONG },
  play: async ({ canvasElement }) => {
    await editRole(within(canvasElement), LONG_NAME);
  },
};

/** Without platform:budgets:write the budget can be read, and the scopes still saved. */
export const EditRoleWithoutBudgetPermission: Story = {
  args: { initialRoles: LONG },
  decorators: signedInWith(POLICY_WRITE_SCOPES),
  play: async ({ canvasElement }) => {
    await editRole(within(canvasElement), LONG_NAME);
  },
};

export const DeleteConfirmation: Story = {
  args: { initialRoles: LONG },
  play: async ({ canvasElement }) => {
    await openRole(within(canvasElement), LONG_NAME);
    await clickWhenEnabled(() => dialog().getByRole('button', { name: 'Delete' }));
  },
};

export const CreateWizard: Story = {
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await clickWhenEnabled(() => canvas.getByRole('button', { name: /create role/i }));
  },
};

export const Phone: Story = { ...PHONE, args: { initialRoles: LONG } };

export const Tablet: Story = { ...TABLET, args: { initialRoles: LONG } };
