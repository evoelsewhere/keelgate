import * as React from 'react';
import { describe, expect, it } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { Modal } from '../modal';
import { SidePanel } from '../side-panel';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from './dropdown-menu';

describe('DropdownMenu', () => {
  it('renders its items as menu items, and a link through asChild', () => {
    render(
      <DropdownMenu open>
        <DropdownMenuTrigger>More</DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuItem asChild>
            <a href="https://example.com/trace">Trace</a>
          </DropdownMenuItem>
          <DropdownMenuItem tone="danger">Delete</DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>,
    );
    expect(screen.getByRole('menu')).toBeTruthy();
    expect(screen.getByRole('menuitem', { name: 'Trace' }).getAttribute('href')).toBe(
      'https://example.com/trace',
    );
    expect(screen.getByRole('menuitem', { name: 'Delete' }).className).toContain(
      'text-status-error',
    );
  });
});

/** A menu whose item opens a dialog, as the row menus of the console do. */
function RowMenu({ Dialog }: { Dialog: typeof Modal | typeof SidePanel }) {
  const [open, setOpen] = React.useState(false);
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger>Actions</DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuItem onSelect={() => setOpen(true)}>Edit</DropdownMenuItem>
          <DropdownMenuItem>Copy</DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <Dialog open={open} onClose={() => setOpen(false)} aria-label="Edit row">
        <button type="button" onClick={() => setOpen(false)}>
          Cancel
        </button>
      </Dialog>
    </>
  );
}

describe('DropdownMenu that opens a dialog', () => {
  // The page takes no clicks while a modal layer is open. It must take them again afterwards.
  it.each([
    ['Modal', Modal],
    ['SidePanel', SidePanel],
  ])('leaves the page usable after the %s closes, with the focus on the trigger', async (_, D) => {
    const user = userEvent.setup();
    render(<RowMenu Dialog={D} />);
    const trigger = screen.getByRole('button', { name: 'Actions' });

    for (const close of [
      () => user.click(screen.getByRole('button', { name: 'Cancel' })),
      () => user.keyboard('{Escape}'),
    ]) {
      await user.click(trigger);
      await user.click(screen.getByRole('menuitem', { name: 'Edit' }));
      await screen.findByRole('dialog');
      await close();
      await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
      await waitFor(() => expect(document.body.style.pointerEvents).toBe(''));
      await waitFor(() => expect(document.activeElement).toBe(trigger));
    }
  });

  it('leaves the page usable after an item that opens nothing', async () => {
    const user = userEvent.setup();
    render(<RowMenu Dialog={Modal} />);
    await user.click(screen.getByRole('button', { name: 'Actions' }));
    await user.click(screen.getByRole('menuitem', { name: 'Copy' }));
    await waitFor(() => expect(document.body.style.pointerEvents).toBe(''));
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Actions' }));
  });
});
