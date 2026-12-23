import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { ApplicationsTab } from './applications-tab';
import { OverviewTab } from './overview-tab';
import PolicyOverviewLoading from '../overview/loading';
import {
  APPLICATIONS,
  PAT_ATTRIBUTION,
  RECENT_GRANTS,
  ROUTE_REGISTRATIONS,
  SOURCE_ATTRIBUTION,
  STATS,
  STATS_DENIED,
  STATS_EMPTY,
  STATS_FAILING,
  USER_ATTRIBUTION,
  VOCABULARY,
} from './policy-mock-data';
import { policyParameters, withPolicy } from './policy-story-setup';
import { PHONE, TABLET } from '@keelgate/components/story-viewports';

const RECENT = {
  grants: RECENT_GRANTS,
  patAttribution: PAT_ATTRIBUTION,
  userAttribution: USER_ATTRIBUTION,
  sourceAttribution: SOURCE_ATTRIBUTION,
};

const meta: Meta<typeof OverviewTab> = {
  title: 'Pages/Policy/Overview',
  component: OverviewTab,
  parameters: { ...policyParameters('/policy/overview') },
  decorators: withPolicy(),
};

export default meta;
type Story = StoryObj<typeof OverviewTab>;

export const Default: Story = {
  args: { stats: STATS, recent: RECENT, vocabulary: VOCABULARY, routes: ROUTE_REGISTRATIONS },
};

/** The last build failed, so the one before it still decides and recent changes are not live. */
export const FailingBundle: Story = {
  args: { ...Default.args, stats: STATS_FAILING },
};

/** The builds failed for too long, so every request of the tenant is refused. */
export const DeniedBundle: Story = {
  args: { ...Default.args, stats: STATS_DENIED },
};

/** A new tenant with nothing registered yet. */
export const Empty: Story = {
  args: {
    stats: STATS_EMPTY,
    recent: { ...RECENT, grants: [] },
    vocabulary: [],
    routes: [],
  },
};

export const Loading: Story = { render: () => <PolicyOverviewLoading /> };

/** The figures came, the grants did not. */
export const GrantsDidNotLoad: Story = { args: { ...Default.args, recent: null } };

/** The figures did not come, so the page shows only that. */
export const LoadError: Story = {
  args: { stats: null, recent: null, vocabulary: null, routes: null },
};

/** At a phone's width: rows, and the figures in two columns. */
export const Phone: Story = { ...PHONE, args: { ...Default.args } };

/** At a tablet's width: rows, below the 1100 px a table needs. */
export const Tablet: Story = { ...TABLET, args: { ...Default.args } };

const withApplications = (applications = APPLICATIONS) => ({
  args: {
    ...Default.args,
    applications: <ApplicationsTab applications={applications} apiAuthoring error={null} />,
  },
  parameters: policyParameters('/policy/overview', { tab: 'applications' }),
});

/** The Applications tab: one added here and one of a file. */
export const Applications: Story = withApplications();

export const ApplicationsEmpty: Story = withApplications([]);

export const ApplicationDetail: Story = {
  ...withApplications(),
  play: async ({ canvasElement }) => {
    await userEvent.click(
      await within(canvasElement).findByLabelText('View details for Operations dashboard'),
    );
  },
};

export const ApplicationAdd: Story = {
  ...withApplications(),
  play: async ({ canvasElement }) => {
    await userEvent.click(
      await within(canvasElement).findByRole('button', { name: 'Add application' }),
    );
  },
};
