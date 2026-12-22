import type { Meta, StoryObj } from '@storybook/react';
import { Stack } from '@keelgate/hades';
import { TenantPicker } from './tenant-picker';

/** The sign-in picker, in the sign-in card, shown when the person's claims match several tenants. */
const meta: Meta<typeof TenantPicker> = {
  title: 'Pages/Sign-in/Tenant picker',
  component: TenantPicker,
  parameters: { layout: 'fullscreen' },
  args: { onPick: () => undefined },
  decorators: [
    (Story) => (
      <Stack align="center" justify="center" minHeight="screen" padding="comfortable">
        <Story />
      </Stack>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof TenantPicker>;

const TWO = [
  { id: 'keelgate-tenant-example', displayName: 'Example Platform' },
  { id: 'keelgate-tenant-example-data', displayName: 'Example Data' },
];

export const TwoTenants: Story = { args: { tenants: TWO } };

export const ManyTenants: Story = {
  args: {
    tenants: [
      'Platform',
      'Data',
      'Machine Learning',
      'Payments',
      'Search',
      'Mobile',
      'Security',
      'Growth',
    ].map((name) => ({
      id: `keelgate-tenant-example-${name.toLowerCase()}`,
      displayName: `Example ${name}`,
    })),
  },
};

export const LongNames: Story = {
  args: {
    tenants: [
      {
        id: 'keelgate-tenant-example',
        displayName: 'Example Platform Engineering and Developer Experience',
      },
      {
        id: 'keelgate-tenant-example-data',
        displayName: 'Example Data Platform, Analytics and Machine Learning Infrastructure',
      },
    ],
  },
};

/** After a pick, while the sign-in for that tenant runs. */
export const Picking: Story = { args: { tenants: TWO, pickingId: 'keelgate-tenant-example-data' } };
