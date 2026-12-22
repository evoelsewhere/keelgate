import { describe, it, expect } from 'vitest';
import { render } from '@testing-library/react';
import { Skeleton } from './skeleton';

describe('Skeleton', () => {
  it('is a wash of the foreground, so it shows on a card in the light theme too', () => {
    const el = render(<Skeleton />).container.firstElementChild!;
    expect(el).toHaveClass('bg-foreground/10');
    expect(el.className).not.toContain('bg-surface');
  });
});
