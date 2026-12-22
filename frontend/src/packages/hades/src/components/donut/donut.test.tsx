import { describe, it, expect } from 'vitest';
import { render, screen } from '@testing-library/react';
import { Donut, donutSegmentColor } from './donut';

describe('donutSegmentColor', () => {
  it('is the accent, then three greys, then one grey for the rest', () => {
    expect([0, 1, 2, 3, 4, 9].map(donutSegmentColor)).toEqual([
      'var(--block-viz-1)',
      'var(--block-viz-2)',
      'var(--block-viz-3)',
      'var(--block-viz-4)',
      'var(--block-viz-rest)',
      'var(--block-viz-rest)',
    ]);
  });
});

describe('Donut', () => {
  it('names its parts and draws one arc for each that has a value', () => {
    const { container } = render(
      <Donut
        segments={[
          { label: 'Custom', value: 3 },
          { label: 'Reserved', value: 1 },
          { label: 'Empty', value: 0 },
        ]}
      />,
    );
    expect(screen.getByRole('img', { name: 'Custom 3, Reserved 1, Empty 0' })).toBeInTheDocument();
    const arcs = [...container.querySelectorAll('circle[stroke]')];
    expect(arcs.map((a) => a.getAttribute('stroke'))).toEqual([
      'var(--block-viz-1)',
      'var(--block-viz-2)',
    ]);
  });
});
