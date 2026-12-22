import { describe, it, expect, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { SegmentedControl } from './segmented-control';

const OPTIONS = [
  { value: 'all', label: 'All', count: 12 },
  { value: 'failed', label: 'Failed', count: 3 },
];

describe('SegmentedControl', () => {
  it('marks the selected option with aria-pressed and an outline, not the accent fill', () => {
    render(
      <SegmentedControl aria-label="Filter" options={OPTIONS} value="all" onChange={() => {}} />,
    );
    const all = screen.getByRole('button', { name: /All/ });
    const failed = screen.getByRole('button', { name: /Failed/ });
    expect(all).toHaveAttribute('aria-pressed', 'true');
    expect(failed).toHaveAttribute('aria-pressed', 'false');
    expect(all.className).not.toMatch(/bg-accent/);
    expect(all).toHaveClass('bg-surface', 'shadow-[inset_0_0_0_1px_var(--color-border)]');
    expect(failed.className).not.toMatch(/shadow-\[inset/);
  });

  it('reports the option a person picks', () => {
    const onChange = vi.fn();
    render(
      <SegmentedControl aria-label="Filter" options={OPTIONS} value="all" onChange={onChange} />,
    );
    fireEvent.click(screen.getByRole('button', { name: /Failed/ }));
    expect(onChange).toHaveBeenCalledWith('failed');
  });

  it('keeps the label as the name of an option that shows only its icon', () => {
    render(
      <SegmentedControl
        aria-label="View"
        value="cards"
        onChange={() => {}}
        options={[
          { value: 'cards', label: 'Card view', hideLabel: true, icon: <svg aria-hidden /> },
        ]}
      />,
    );
    const button = screen.getByRole('button', { name: 'Card view' });
    expect(button).toHaveAttribute('title', 'Card view');
    expect(button).toHaveTextContent('');
  });

  it('draws a mono label for an identifier', () => {
    render(
      <SegmentedControl
        aria-label="Resource"
        value="agents"
        onChange={() => {}}
        options={[{ value: 'agents', label: 'agents:runs', mono: true }]}
      />,
    );
    expect(screen.getByText('agents:runs')).toHaveClass('font-mono');
  });
});
