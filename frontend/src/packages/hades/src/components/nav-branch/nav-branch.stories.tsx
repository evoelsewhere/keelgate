import * as React from 'react';
import type { Meta, StoryObj } from '@storybook/react';
import { Button } from '../button/button';
import { Icon } from '../icon/icon';
import { NavItem } from '../nav-item/nav-item';
import { NavRow } from '../nav-row/nav-row';
import { Stack } from '../layout/stack';
import { NavBranch } from './nav-branch';

/**
 * NavBranch
 *
 * A sidebar item with child items. The parent row stays in view and the children open beneath
 * it, set in from the left with a hairline marking the branch.
 */
const meta: Meta<typeof NavBranch> = {
  title: 'Hades/Molecules/NavBranch',
  component: NavBranch,
  tags: ['autodocs'],
  parameters: { layout: 'padded' },
};

export default meta;
type Story = StoryObj<typeof NavBranch>;

function Demo({ startOpen }: { startOpen: boolean }) {
  const [open, setOpen] = React.useState(startOpen);
  return (
    <Stack gap="tight" className="w-64 rounded-lg bg-surface p-2">
      <NavBranch
        open={open}
        onOpenChange={setOpen}
        row={
          <NavRow
            action={
              <Button
                variant="muted"
                size="icon-sm"
                aria-label={`${open ? 'Hide' : 'Show'} Integrations pages`}
                aria-expanded={open}
                onClick={() => setOpen(!open)}
              >
                <Icon name={open ? 'chevron-down' : 'chevron-right'} size="2xs" />
              </Button>
            }
          >
            <NavItem icon={<Icon name="webhook" />} asChild>
              <a href="#">Integrations</a>
            </NavItem>
          </NavRow>
        }
      >
        <NavRow>
          <NavItem size="sm" asChild>
            <a href="#">Connections</a>
          </NavItem>
        </NavRow>
        <NavRow>
          <NavItem size="sm" state="active" asChild>
            <a href="#">MCP servers</a>
          </NavItem>
        </NavRow>
      </NavBranch>
    </Stack>
  );
}

export const Open: Story = { render: () => <Demo startOpen /> };
export const Closed: Story = { render: () => <Demo startOpen={false} /> };
