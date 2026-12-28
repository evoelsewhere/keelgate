import { describe, it, expect, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { MetricStrip } from './metric-strip';

const FIGURES = [
  { id: 'runs', label: 'Runs', value: 46, hint: '38 triggered, 8 manual' },
  { id: 'failed', label: 'Failed', value: 3, tone: 'error' as const, hint: 'last 7 days' },
];

describe('MetricStrip', () => {
  it('is a description list when no figure filters', () => {
    render(<MetricStrip aria-label="Run figures" metrics={FIGURES} />);
    const list = screen.getByLabelText('Run figures');
    expect(list.tagName).toBe('DL');
    expect(screen.getByText('Runs').tagName).toBe('DT');
    expect(screen.getByText('46').tagName).toBe('DD');
    expect(screen.queryByRole('button')).toBeNull();
  });

  it('stands between two hairlines, with no fill', () => {
    render(<MetricStrip aria-label="Run figures" metrics={FIGURES} />);
    const strip = screen.getByLabelText('Run figures');
    expect(strip).toHaveClass('border-y', 'border-border-subtle');
    expect(strip.className).not.toContain('bg-');
  });

  it('gives a hint that may be cut its full text as title', () => {
    render(<MetricStrip aria-label="Run figures" metrics={FIGURES} />);
    expect(screen.getByTitle('38 triggered, 8 manual')).toHaveTextContent('38 triggered, 8 manual');
  });

  it('is a named group of toggle buttons when a figure filters', () => {
    const onSelect = vi.fn();
    const metrics = [FIGURES[0]!, { ...FIGURES[1]!, onSelect, selected: false }];
    const { rerender } = render(<MetricStrip aria-label="Run figures" metrics={metrics} />);
    expect(screen.getByRole('group', { name: 'Run figures' })).toBeInTheDocument();
    const failed = screen.getByRole('button', { name: /Failed/ });
    expect(failed).toHaveAttribute('aria-pressed', 'false');
    expect(screen.getAllByRole('button')).toHaveLength(1);
    fireEvent.click(failed);
    expect(onSelect).toHaveBeenCalledOnce();

    rerender(
      <MetricStrip aria-label="Run figures" metrics={[{ ...metrics[1]!, selected: true }]} />,
    );
    expect(screen.getByRole('button', { name: /Failed/ })).toHaveAttribute('aria-pressed', 'true');
  });

  it('keeps the labels and hides the values while loading', () => {
    render(<MetricStrip aria-label="Run figures" loading metrics={FIGURES} />);
    expect(screen.getByText('Runs')).toBeInTheDocument();
    expect(screen.queryByText('46')).toBeNull();
    expect(screen.queryByText('last 7 days')).toBeNull();
    expect(screen.getByLabelText('Run figures')).toHaveAttribute('aria-busy', 'true');
    expect(document.querySelectorAll('[data-slot="metric-placeholder"]')).toHaveLength(2);
  });
});
