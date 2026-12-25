import { describe, it, expect } from 'vitest';
import { render, screen } from '@testing-library/react';
import { NavItem } from './nav-item';
import { Icon } from '../icon/icon';

describe('NavItem', () => {
  it('renders a link carrying its icon, label and slot name', () => {
    render(
      <NavItem icon={<Icon name="bot" />} asChild>
        <a href="#agents">Agents</a>
      </NavItem>,
    );
    const link = screen.getByRole('link', { name: 'Agents' });
    expect(link).toHaveAttribute('href', '#agents');
    expect(link).toHaveAttribute('data-slot', 'nav-item');
  });

  it('marks the active state with a grey fill, not an accent fill', () => {
    render(
      <NavItem state="active" asChild>
        <a href="#x">X</a>
      </NavItem>,
    );
    const link = screen.getByRole('link', { name: 'X' });
    expect(link.className).toContain('bg-foreground/[0.07]');
    expect(link.className).not.toContain('bg-accent');
  });

  it('is a 32 px row, and a 28 px row when small, so a whole menu fits a laptop screen', () => {
    render(
      <>
        <NavItem asChild>
          <a href="#a">A</a>
        </NavItem>
        <NavItem size="sm" asChild>
          <a href="#b">B</a>
        </NavItem>
      </>,
    );
    expect(screen.getByRole('link', { name: 'A' })).toHaveClass('min-h-8');
    expect(screen.getByRole('link', { name: 'A' })).toHaveAttribute('data-size', 'md');
    expect(screen.getByRole('link', { name: 'B' })).toHaveClass('min-h-7');
    expect(screen.getByRole('link', { name: 'B' })).toHaveAttribute('data-size', 'sm');
  });

  it('draws a larger icon on request, in a row of the same height', () => {
    render(
      <NavItem iconSize="lg" asChild>
        <a href="#a">A</a>
      </NavItem>,
    );
    const link = screen.getByRole('link', { name: 'A' });
    expect(link).toHaveClass('min-h-8', '[&_svg]:size-[18px]');
    expect(link).not.toHaveClass('[&_svg]:size-4');
  });

  it('draws the double-ring focus pattern', () => {
    render(
      <NavItem asChild>
        <a href="#x">X</a>
      </NavItem>,
    );
    expect(screen.getByRole('link', { name: 'X' }).className).toContain(
      'focus-visible:shadow-[0_0_0_2px_var(--color-background),0_0_0_4px_var(--color-accent)]',
    );
  });

  it('shows a badge with its status dot and a label for screen readers', () => {
    const { container } = render(
      <NavItem badge={3} badgeTone="pending" badgeLabel="3 runs running" asChild>
        <a href="#runs">Runs</a>
      </NavItem>,
    );
    const badge = screen.getByLabelText('3 runs running');
    expect(badge).toHaveTextContent('3');
    expect(
      container.querySelector('[data-slot="nav-item-badge"] .bg-status-pending'),
    ).not.toBeNull();
  });

  it('shows a neutral badge as a count alone', () => {
    const { container } = render(
      <NavItem badge={4} asChild>
        <a href="#x">X</a>
      </NavItem>,
    );
    expect(screen.getByLabelText('4 items')).toBeInTheDocument();
    expect(container.querySelector('[data-slot="nav-item-badge"] [class*="bg-status"]')).toBeNull();
  });

  it('collapses to the icon: the label stays for screen readers and the count becomes a dot', () => {
    const { container } = render(
      <NavItem
        collapsed
        icon={<Icon name="bot" />}
        badge={2}
        badgeTone="error"
        badgeLabel="2 failed"
        asChild
      >
        <a href="#runs">Runs</a>
      </NavItem>,
    );
    const label = container.querySelector('[data-slot="nav-item-label"]');
    expect(label).toHaveClass('sr-only');
    expect(screen.getByRole('link', { name: /Runs/ })).toHaveTextContent('2 failed');
    expect(container.querySelector('[data-slot="nav-item-badge-dot"]')).toHaveClass(
      'bg-status-error',
    );
    expect(container.querySelector('[data-slot="nav-item-badge"]')).toBeNull();
  });

  it('is a button of type button when it is not a link, and a disabled one ignores pointers', () => {
    render(<NavItem state="disabled">Soon</NavItem>);
    const button = screen.getByRole('button', { name: 'Soon' });
    expect(button).toHaveAttribute('type', 'button');
    expect(button).toHaveClass('pointer-events-none');
  });
});
