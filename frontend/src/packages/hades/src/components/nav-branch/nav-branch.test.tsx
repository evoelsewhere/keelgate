import { describe, it, expect, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { NavBranch } from './nav-branch';

function Branch({
  open,
  onOpenChange = () => {},
}: {
  open: boolean;
  onOpenChange?: (o: boolean) => void;
}) {
  return (
    <NavBranch
      open={open}
      onOpenChange={onOpenChange}
      row={<button onClick={() => onOpenChange(!open)}>Skills</button>}
    >
      <a href="#bundles">Bundles</a>
    </NavBranch>
  );
}

describe('NavBranch', () => {
  it('shows the children while open', () => {
    render(<Branch open />);
    expect(screen.getByRole('link', { name: 'Bundles' })).toBeInTheDocument();
  });

  it('hides the children while closed, and keeps the parent row', () => {
    render(<Branch open={false} />);
    expect(screen.queryByRole('link', { name: 'Bundles' })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Skills' })).toBeInTheDocument();
  });

  it('reports the state its parent row asks for', async () => {
    const onOpenChange = vi.fn();
    render(<Branch open={false} onOpenChange={onOpenChange} />);
    await userEvent.setup().click(screen.getByRole('button', { name: 'Skills' }));
    expect(onOpenChange).toHaveBeenCalledWith(true);
  });

  it('carries its state for styling', () => {
    const { container } = render(<Branch open />);
    expect(container.querySelector('[data-slot="nav-branch"]')).toHaveAttribute(
      'data-state',
      'open',
    );
  });
});
