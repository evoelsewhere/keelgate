import type { Meta, StoryObj } from '@storybook/react';
import RoutesLoading from '../routes/loading';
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

/** A service, a path and a scope longer than a phone is wide. */
export const LongNames: Story = {
  args: {
    initialRegistrations: [
      {
        // Sorts first, so it is in view.
        service: 'analytics-engineering-productivity-metrics-warehouse',
        tenant_id: '',
        registered_at: '2026-01-01T00:00:00Z',
        routes: [
          {
            path_prefix: '/v1/metrics/deployment-frequency-and-lead-time/teams/{team}/incidents',
            method: 'DELETE',
            required_scope: 'engineering:productivity-metrics:deployment-frequency:delete',
          },
        ],
      },
      ...ROUTE_REGISTRATIONS,
    ],
  },
};

export const Loading: Story = { render: () => <RoutesLoading /> };

/** At a phone's width (360 px): rows. */
export const Phone: Story = { ...PHONE };

/** At a tablet's width (768 px). */
export const Tablet: Story = { ...TABLET };
