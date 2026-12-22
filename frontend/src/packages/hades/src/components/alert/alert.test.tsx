import { describe, it, expect } from 'vitest';
import { render, screen } from '@testing-library/react';
import { Alert } from './alert';

describe('Alert', () => {
  it.each([
    ['error', 'bg-status-error'],
    ['warning', 'bg-status-degraded'],
    ['info', 'bg-accent'],
  ] as const)('carries %s in its dot, on a neutral surface', (variant, dotClass) => {
    render(<Alert variant={variant}>Message</Alert>);
    const alert = screen.getByRole('alert');
    expect(alert).toHaveTextContent('Message');
    expect(alert.querySelector('[data-slot="alert-dot"]')).toHaveClass(dotClass);
    expect(alert.className).not.toMatch(/status-|accent/);
  });

  it('keeps a role and a label given to it', () => {
    render(
      <Alert role="status" aria-label="Saved">
        Saved
      </Alert>,
    );
    expect(screen.getByRole('status', { name: 'Saved' })).toBeInTheDocument();
  });
});
