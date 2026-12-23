import type { Meta, StoryObj } from '@storybook/react';
import { useState } from 'react';
import { headerRow, HeaderRows } from './header-rows';

const meta: Meta<typeof HeaderRows> = {
  title: 'App/Molecules/HeaderRows',
  component: HeaderRows,
  parameters: { layout: 'padded' },
  render: function Render(args) {
    const [rows, setRows] = useState(args.rows);
    return <HeaderRows {...args} rows={rows} onChange={setRows} />;
  },
};

export default meta;
type Story = StoryObj<typeof HeaderRows>;

export const NamesAndPrefixes: Story = {
  args: { label: 'Header', withPrefix: true, rows: [headerRow('Authorization', 'Bearer ')] },
};

export const Credentials: Story = {
  args: {
    label: 'Credential header',
    hint: 'Stored encrypted and never shown again.',
    withPrefix: true,
    withValue: true,
    secretValue: true,
    rows: [headerRow('Authorization', 'Bearer ')],
  },
};

export const Empty: Story = { args: { label: 'Plain header', withValue: true, rows: [] } };
