import { describe, it, expect } from 'vitest';
import { render, screen } from '@testing-library/react';
import { EmptyState } from './empty-state';

const props = {
  icon: 'box',
  title: 'No skills yet',
  description: 'Your Marketplaces have no skills that you can view.',
} as const;

describe('EmptyState', () => {
  it('draws a card with a small title, the description and the action', () => {
    const { container } = render(<EmptyState {...props} action={<button>Add one</button>} />);
    expect(screen.getByRole('heading', { level: 4, name: 'No skills yet' })).toBeInTheDocument();
    expect(screen.getByText(props.description)).toHaveClass('text-sm', 'text-muted');
    expect(screen.getByRole('button', { name: 'Add one' })).toBeInTheDocument();
    expect(container.firstElementChild).toHaveClass('bg-surface');
  });

  it('draws no card when bare, for use inside a table or a card', () => {
    const { container } = render(<EmptyState {...props} bare />);
    expect(container.querySelector('.bg-surface')).toBeNull();
    expect(container.firstElementChild).toHaveAttribute('data-slot', 'empty-state');
    expect(screen.getByRole('heading', { name: 'No skills yet' })).toBeInTheDocument();
  });
});
