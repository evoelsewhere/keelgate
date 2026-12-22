import type { Meta, StoryObj } from '@storybook/react';
import { Example } from '../../docs/story-ui';
import { Button } from '../button/button';
import { Icon } from '../icon/icon';
import { NavItem } from '../nav-item/nav-item';
import { Stack } from '../layout/stack';
import { NavRow } from './nav-row';

/**
 * NavRow
 *
 * One row of a sidebar list: a nav item with an optional action on its right, such as the chevron
 * that opens an item's child pages.
 */
const meta: Meta<typeof NavRow> = {
  title: 'Hades/Molecules/NavRow',
  component: NavRow,
  tags: ['autodocs'],
  parameters: { layout: 'padded' },
};

export default meta;
type Story = StoryObj<typeof NavRow>;

export const Overview: Story = {
  render: () => (
    <div className="max-w-xl space-y-8">
      <Example title="Plain">
        <Stack gap="tight" className="w-64 rounded-lg bg-surface p-2">
          <NavRow>
            <NavItem state="active" icon={<Icon name="play-circle" />} asChild>
              <a href="#">Runs</a>
            </NavItem>
          </NavRow>
          <NavRow>
            <NavItem icon={<Icon name="bot" />} badge={2} badgeTone="pending" asChild>
              <a href="#">Agents</a>
            </NavItem>
          </NavRow>
        </Stack>
      </Example>
      <Example title="With an action">
        <Stack gap="tight" className="w-64 rounded-lg bg-surface p-2">
          <NavRow
            action={
              <Button variant="muted" size="icon-sm" aria-label="Show Skills pages">
                <Icon name="chevron-right" size="2xs" />
              </Button>
            }
          >
            <NavItem icon={<Icon name="box" />} asChild>
              <a href="#">Skills</a>
            </NavItem>
          </NavRow>
        </Stack>
      </Example>
    </div>
  ),
};
