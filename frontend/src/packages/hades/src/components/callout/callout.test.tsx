import { describe, it, expect } from 'vitest';
import { render } from '@testing-library/react';
import { Callout } from './callout';

function draw(ui: React.ReactElement) {
  const callout = render(ui).container.querySelector('[data-slot="callout"]')!;
  return { callout, dot: callout.querySelector('[data-slot="callout-dot"]') };
}

describe('Callout', () => {
  it.each([
    ['warning', 'bg-status-degraded'],
    ['success', 'bg-status-healthy'],
    ['error', 'bg-status-error'],
  ] as const)('carries %s in its dot, on a neutral surface', (variant, dotClass) => {
    const { callout, dot } = draw(<Callout variant={variant}>Copy</Callout>);
    expect(dot).toHaveClass(dotClass);
    expect(callout.className).not.toMatch(/status-|accent/);
  });

  it('has no dot for explanatory copy, which has no status', () => {
    const { callout, dot } = draw(<Callout>Copy</Callout>);
    expect(dot).toBeNull();
    expect(callout.className).not.toMatch(/status-|accent/);
  });
});
