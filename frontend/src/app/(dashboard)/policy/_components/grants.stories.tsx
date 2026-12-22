import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { GrantsTab } from './grants-tab';
import {
  AVAILABLE_SCOPES,
  GRANTS,
  MANY_GRANTS,
  PAT_ATTRIBUTION,
  SOURCE_ATTRIBUTION,
  USER_ATTRIBUTION,
} from './policy-mock-data';
import { clickWhenEnabled, policyParameters, withPolicy } from './policy-story-setup';
import { PHONE, TABLET } from '@keelgate/components/story-viewports';

/**
 * Only a person's grant can be created or deleted here. Agent, trigger and token grants stay in
 * the list, read-only, with a link to the agent, trigger or token that owns them.
 */
const meta: Meta<typeof GrantsTab> = {
  title: 'Pages/Policy/Grants',
  component: GrantsTab,
  parameters: { ...policyParameters('/policy/grants') },
  decorators: withPolicy(),
  args: {
    initialGrants: GRANTS,
    availableScopes: AVAILABLE_SCOPES,
    patAttribution: PAT_ATTRIBUTION,
    userAttribution: USER_ATTRIBUTION,
    sourceAttribution: SOURCE_ATTRIBUTION,
    initialError: null,
    page: 1,
    limit: 50,
    total: GRANTS.length,
  },
};

export default meta;
type Story = StoryObj<typeof GrantsTab>;

/** Source grants name their source; the GitHub Integration's links to the Integration. */
export const Default: Story = {};

/** The table view, where the source grants show their names and owner links. */
export const TriggerSourcesInTable: Story = {
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByRole('button', { name: 'List view' }));
    await canvas.findByText('github-example-org');
  },
};

/** A grant's detail: every scope and the whole principal ID, from its table row. */
export const DetailOpen: Story = {
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByRole('button', { name: 'List view' }));
    await userEvent.click((await canvas.findAllByRole('row', { name: /^View details for/ }))[0]!);
  },
};

export const Many: Story = {
  args: { initialGrants: MANY_GRANTS.slice(0, 20), total: MANY_GRANTS.length },
};

/** Identifiers and scopes far longer than a card: they truncate, and the detail modal shows them whole. */
export const LongIdentifiers: Story = {
  args: {
    initialGrants: [
      {
        ...GRANTS[0]!,
        id: 'grt_long',
        principal_type: 'AGENT',
        principal_id:
          'agent:engineering-platform-eu-west-production/ci-failure-investigator-with-a-very-long-name',
        scopes: [
          'mcp:github-example-organization-engineering:repositories:contents:write',
          ...AVAILABLE_SCOPES,
        ],
      },
      ...GRANTS,
    ],
  },
};

export const Empty: Story = {
  args: { initialGrants: [], total: 0 },
};

/** The create wizard opened from the header button. */
export const CreateWizard: Story = {
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await clickWhenEnabled(() => canvas.getByRole('button', { name: /create grant/i }));
  },
};

/** At a phone's width (360 px): cards, stacked sections, full-width controls. */
export const Phone: Story = { ...PHONE };

/** At a tablet's width (768 px): the narrowest width with the sidebar rail and tables. */
export const Tablet: Story = { ...TABLET };
