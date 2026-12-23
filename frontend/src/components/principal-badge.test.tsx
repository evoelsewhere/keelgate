import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { PrincipalBadge, principalLabel } from './principal-badge';

describe('PrincipalBadge', () => {
  it.each([
    ['AGENT', 'Agent'],
    ['HUMAN', 'Person'],
    ['PAT', 'API key'],
  ])('shows the %s type as %s', (type, label) => {
    render(<PrincipalBadge type={type} />);
    expect(screen.getByText(label)).toBeInTheDocument();
  });

  it('labels the SERVICE type "Trigger"', () => {
    render(<PrincipalBadge type="SERVICE" />);
    expect(screen.getByText('Trigger')).toBeInTheDocument();
    expect(screen.queryByText('SERVICE')).toBeNull();
  });

  it('maps only SERVICE to a different label', () => {
    expect(principalLabel('SERVICE')).toBe('Trigger');
    expect(principalLabel('AGENT')).toBe('Agent');
    expect(principalLabel('SOMETHING_ELSE')).toBe('SOMETHING_ELSE');
    expect(principalLabel('constructor')).toBe('constructor');
    expect(principalLabel('toString')).toBe('toString');
  });

  it('tells the types apart by icon on one neutral chip, never by colour', () => {
    const look = (type: string) => {
      const { container, unmount } = render(<PrincipalBadge type={type} />);
      const badge = container.querySelector('[data-slot="badge"]')!;
      const result = { chip: badge.className, icon: badge.querySelector('svg')?.innerHTML };
      unmount();
      return result;
    };
    const known = ['AGENT', 'HUMAN', 'PAT', 'SERVICE'].map(look);
    expect(new Set(known.map((l) => l.icon)).size).toBe(4);
    expect(new Set(known.map((l) => l.chip)).size).toBe(1);
    expect(known[0]!.chip).not.toMatch(/status-|accent/);
    expect(look('SOMETHING_ELSE').icon).toBeUndefined();
  });
});
