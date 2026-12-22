import { describe, it, expect, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { NavSection } from './nav-section';

function Section(props: Partial<React.ComponentProps<typeof NavSection>>) {
  return (
    <NavSection label="Control Plane" open onOpenChange={() => {}} {...props}>
      <a href="/runs">Runs</a>
    </NavSection>
  );
}

describe('NavSection', () => {
  it('is a group named by its label', () => {
    render(<Section />);
    expect(screen.getByRole('group', { name: 'Control Plane' })).toBeInTheDocument();
  });

  it('folds from its label row and says whether it is open', async () => {
    const onOpenChange = vi.fn();
    render(<Section onOpenChange={onOpenChange} />);
    const toggle = screen.getByRole('button', { name: 'Control Plane' });
    expect(toggle).toHaveAttribute('aria-expanded', 'true');
    await userEvent.setup().click(toggle);
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  it('hides its items while folded', () => {
    render(<Section open={false} />);
    expect(screen.queryByRole('link', { name: 'Runs' })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Control Plane' })).toHaveAttribute(
      'aria-expanded',
      'false',
    );
  });

  it('shows a badge, with its status dot, beside the label whether open or folded', () => {
    const { container, rerender } = render(
      <Section badge={2} badgeLabel="2 failed" badgeTone="error" />,
    );
    expect(screen.getByLabelText('2 failed')).toHaveTextContent('2');
    expect(
      container.querySelector('[data-slot="nav-section-badge"] .bg-status-error'),
    ).not.toBeNull();
    rerender(<Section open={false} badge={2} badgeLabel="2 failed" badgeTone="error" />);
    expect(screen.getByLabelText('2 failed')).toBeInTheDocument();
  });

  it('has no label row and no folding in the rail, but stays a named group', () => {
    const { container } = render(<Section rail open={false} />);
    expect(container.querySelector('[data-slot="nav-section-header"]')).toBeNull();
    expect(screen.getByRole('group', { name: 'Control Plane' })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Runs' })).toBeInTheDocument();
  });
});
