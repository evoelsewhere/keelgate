import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';

import { StatusChip } from './status-chip';

describe('StatusChip', () => {
  it('names the status in words beside the dot', () => {
    render(<StatusChip status="error">3 failed</StatusChip>);
    expect(screen.getByText('3 failed')).toBeTruthy();
  });

  it('keeps the status colour on the dot, never on the chip', () => {
    const { container } = render(<StatusChip status="degraded">Auto-paused</StatusChip>);
    const chip = container.querySelector('[data-slot="badge"]');
    expect(chip?.className).not.toMatch(/status-degraded/);
    expect(chip?.querySelector('span')?.className).toMatch(/status-degraded/);
  });
});
