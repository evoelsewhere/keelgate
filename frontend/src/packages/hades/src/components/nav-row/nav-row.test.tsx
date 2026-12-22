import { describe, it, expect } from 'vitest';
import { render, screen } from '@testing-library/react';
import { NavRow } from './nav-row';

describe('NavRow', () => {
  it('renders its item with no action by default', () => {
    const { container } = render(
      <NavRow>
        <a href="#x">X</a>
      </NavRow>,
    );
    expect(container.querySelector('[data-slot="nav-row"]')).not.toBeNull();
    expect(container.querySelector('[data-slot="nav-row-action"]')).toBeNull();
  });

  it('renders the action after the item', () => {
    render(
      <NavRow action={<button aria-label="Open">v</button>}>
        <a href="#x">X</a>
      </NavRow>,
    );
    const link = screen.getByRole('link', { name: 'X' });
    const action = screen.getByRole('button', { name: 'Open' });
    expect(link.compareDocumentPosition(action) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });
});
