import * as React from 'react';
import type { Meta, StoryObj } from '@storybook/react';
import { Example } from '../../docs/story-ui';
import { Icon } from '../icon/icon';
import { NavItem } from '../nav-item/nav-item';
import { NavRow } from '../nav-row/nav-row';
import { Stack } from '../layout/stack';
import { NavSection } from './nav-section';

/**
 * NavSection
 *
 * A labelled group of sidebar items. The label row folds the group and shows an optional count; a
 * In the icon rail the label row goes and the group
 * stays open.
 */
const meta: Meta<typeof NavSection> = {
  title: 'Hades/Molecules/NavSection',
  component: NavSection,
  tags: ['autodocs'],
  parameters: { layout: 'padded' },
};

export default meta;
type Story = StoryObj<typeof NavSection>;

const items = (collapsed = false) => (
  <>
    <NavRow>
      <NavItem state="active" collapsed={collapsed} icon={<Icon name="play-circle" />} asChild>
        <a href="#">Runs</a>
      </NavItem>
    </NavRow>
    <NavRow>
      <NavItem collapsed={collapsed} icon={<Icon name="bot" />} asChild>
        <a href="#">Agents</a>
      </NavItem>
    </NavRow>
  </>
);

function Demo(props: Partial<React.ComponentProps<typeof NavSection>>) {
  const [open, setOpen] = React.useState(props.open ?? true);
  return (
    <NavSection label="Control Plane" {...props} open={open} onOpenChange={setOpen}>
      {items(props.rail)}
    </NavSection>
  );
}

export const Overview: Story = {
  render: () => (
    <div className="max-w-xl space-y-8">
      <Example title="Open, with a status count">
        <Stack className="w-64 rounded-lg bg-surface p-2">
          <Demo badge={2} badgeTone="error" badgeLabel="2 runs failed" />
        </Stack>
      </Example>
      <Example title="Folded">
        <Stack className="w-64 rounded-lg bg-surface p-2">
          <Demo open={false} badge={2} badgeTone="error" badgeLabel="2 runs failed" />
        </Stack>
      </Example>
      <Example title="Icon rail">
        <Stack className="w-14 rounded-lg bg-surface p-2">
          <Demo rail />
        </Stack>
      </Example>
    </div>
  ),
};
