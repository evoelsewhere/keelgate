import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { dashboardPage, sessionRoutes } from '@keelgate/storybook/dashboard-frame';
import { mockApi } from '@keelgate/storybook/mock-api';
import { PHONE, TABLET } from '@keelgate/components/story-viewports';
import { GrantsTab } from './grants-tab';
import GrantsLoading from '../grants/loading';
import PolicyLayout from '../overview/layout';
import {
  AVAILABLE_SCOPES,
  GRANTS,
  MANY_GRANTS,
  PAT_ATTRIBUTION,
  POLICY_WRITE_SCOPES,
  SOURCE_ATTRIBUTION,
  USER_ATTRIBUTION,
} from './policy-mock-data';
import { clickWhenEnabled, policyParameters } from './policy-story-setup';
import type { Grant } from '../_types';

const COUNTS = GRANTS.reduce<Record<string, number>>(
  (counts, g) => ({ ...counts, [g.principal_type]: (counts[g.principal_type] ?? 0) + 1 }),
  {},
);

const PERSON = GRANTS.find((g) => g.principal_type === 'HUMAN')!;

/** A person and an agent whose names, ids and scopes are far longer than any column. */
const LONG: Grant[] = [
  {
    ...PERSON,
    id: 'grt_long_person',
    principal_id: 'usr_long',
    scopes: [
      'mcp:github-example-organization-engineering:repositories:contents:write',
      ...AVAILABLE_SCOPES,
    ],
    budget: { limit_usd: 125000, reset_cadence: 'monthly', per_run_limit_usd: 2500 },
  },
  {
    ...GRANTS[0]!,
    id: 'grt_long_agent',
    principal_type: 'AGENT',
    principal_id:
      'agent:engineering-platform-eu-west-production/ci-failure-investigator-with-a-very-long-name',
  },
  ...GRANTS,
];

const LONG_NAME = 'Alexandra Konstantinopolitou-Vanderbergh (Platform Engineering, EMEA)';

const PEOPLE = {
  ...USER_ATTRIBUTION,
  usr_long: { id: 'usr_long', email: '', display_name: LONG_NAME },
};

/** The grants of a tenant: a table from 1100 px, rows below it. Only a person's is changed here. */
const meta: Meta<typeof GrantsTab> = {
  title: 'Pages/Policy/Grants',
  component: GrantsTab,
  parameters: { ...policyParameters('/policy/grants') },
  decorators: [
    dashboardPage(sessionRoutes([...POLICY_WRITE_SCOPES, 'platform:budgets:write']), PolicyLayout),
  ],
  args: {
    initialGrants: GRANTS,
    availableScopes: AVAILABLE_SCOPES,
    patAttribution: PAT_ATTRIBUTION,
    userAttribution: PEOPLE,
    sourceAttribution: SOURCE_ATTRIBUTION,
    initialError: null,
    page: 1,
    limit: 50,
    total: GRANTS.length,
    counts: COUNTS,
  },
};

export default meta;
type Story = StoryObj<typeof GrantsTab>;

type Canvas = ReturnType<typeof within>;

/** Opens a grant from its row, whether the page shows a table or rows. */
async function openGrant(canvas: Canvas, name: RegExp | string) {
  const label = typeof name === 'string' ? `Open grant for ${name}` : name;
  await clickWhenEnabled(
    () => canvas.queryByRole('row', { name: label }) ?? canvas.getByRole('button', { name: label }),
  );
}

const dialog = () => within(within(document.body).getByRole('dialog'));

const longArgs = { initialGrants: LONG, total: LONG.length };

export const Default: Story = {};

export const LongIdentifiers: Story = { args: longArgs };

/** More than one page: the search reads the page, and the type filter goes to the server. */
export const ManyPages: Story = {
  args: { initialGrants: MANY_GRANTS.slice(0, 20), total: 240, limit: 20 },
};

export const Loading: Story = { render: () => <GrantsLoading /> };

export const Empty: Story = { args: { initialGrants: [], total: 0, counts: {} } };

export const NoneOfType: Story = { args: { initialGrants: [], total: 0, type: 'PAT' } };

export const LoadError: Story = {
  args: { initialGrants: [], total: 0, initialError: 'The policy service did not answer.' },
};

export const ReadOnly: Story = {
  decorators: [mockApi(sessionRoutes(['platform:grants:read', 'platform:roles:read']))],
};

export const PersonGrant: Story = {
  args: longArgs,
  play: async ({ canvasElement }) => {
    await openGrant(within(canvasElement), LONG_NAME);
  },
};

/** An agent's grant says where it is changed and links there. */
export const AgentGrant: Story = {
  args: longArgs,
  play: async ({ canvasElement }) => {
    await openGrant(within(canvasElement), /ci-failure-investigator-with-a-very-long-name/);
  },
};

export const Revoke: Story = {
  args: longArgs,
  play: async ({ canvasElement }) => {
    await openGrant(within(canvasElement), LONG_NAME);
    await clickWhenEnabled(() => dialog().getByRole('button', { name: 'Revoke' }));
  },
};

export const EditBudget: Story = {
  args: longArgs,
  play: async ({ canvasElement }) => {
    await openGrant(within(canvasElement), LONG_NAME);
    await clickWhenEnabled(() => dialog().getByRole('button', { name: 'Edit budget' }));
  },
};

export const CreateWizard: Story = {
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await clickWhenEnabled(() => canvas.getByRole('button', { name: /create grant/i }));
    await userEvent.tab();
  },
};

export const Phone: Story = { ...PHONE, args: longArgs };

export const Tablet: Story = { ...TABLET, args: longArgs };
