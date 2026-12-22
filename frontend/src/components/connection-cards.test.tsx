import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import type { ConnectionCatalogEntry } from '@keelgate/shared/api';

import { ConnectionCards, ownedFirst } from './connection-cards';

const AVAILABLE = [
  { name: 'github', adapter: 'github', actions: ['issues:read'], baseline: [] },
] as unknown as ConnectionCatalogEntry[];

describe('ConnectionCards rows', () => {
  it('grants every action from anywhere on the row, and opens from the chevron', () => {
    const onChange = vi.fn();
    render(<ConnectionCards available={AVAILABLE} value={[]} onChange={onChange} />);
    fireEvent.click(screen.getByText('connection:github'));
    expect(onChange).toHaveBeenCalledWith([{ connection: 'github', actions: ['issues:read'] }]);
    onChange.mockClear();
    fireEvent.click(screen.getByRole('button', { name: 'Expand github actions' }));
    expect(screen.getByRole('checkbox', { name: 'Grant github issues:read' })).toBeInTheDocument();
    expect(onChange).not.toHaveBeenCalled();
  });
});

describe('ConnectionCards opened card', () => {
  const granted = [{ connection: 'github', actions: ['issues:read'] }];

  it('toggles an action from anywhere on its row', () => {
    const onChange = vi.fn();
    render(<ConnectionCards available={AVAILABLE} value={[]} onChange={onChange} />);
    fireEvent.click(screen.getByRole('button', { name: 'Expand github actions' }));
    fireEvent.click(screen.getByText('issues:read'));
    expect(onChange).toHaveBeenCalledWith(granted);
  });

  it('neither grants nor removes from a press on the chevron', () => {
    const onChange = vi.fn();
    render(<ConnectionCards available={AVAILABLE} value={granted} onChange={onChange} />);
    fireEvent.click(screen.getByRole('button', { name: 'Expand github actions' }));
    fireEvent.click(screen.getByRole('button', { name: 'Collapse github actions' }));
    expect(onChange).not.toHaveBeenCalled();
  });
});

describe('ConnectionCards with an Integration connection', () => {
  const MIXED: ConnectionCatalogEntry[] = [
    { name: 'prod-cluster', adapter: 'kubernetes', actions: ['pods:read'], baseline: [] },
    {
      name: 'github-example-org',
      adapter: 'github_app',
      actions: ['issues:read'],
      baseline: [],
      integration: 'github-example-org',
    },
  ];

  it('lists the Integration connection first, labelled with where it comes from', () => {
    render(<ConnectionCards available={MIXED} value={[]} onChange={vi.fn()} />);
    const grants = screen.getAllByRole('checkbox', { name: /^Grant all / });
    expect(grants.map((c) => c.getAttribute('aria-label'))).toEqual([
      'Grant all github-example-org actions',
      'Grant all prod-cluster actions',
    ]);
    expect(screen.getByText('from github-example-org')).toBeTruthy();
  });
});

describe('ownedFirst', () => {
  it('keeps each Integration together ahead of the rest, the rest in order', () => {
    const items = [
      { id: 'a' },
      { id: 'b', integration: 'slack-ops' },
      { id: 'c' },
      { id: 'd', integration: 'github-example-org' },
      { id: 'e', integration: 'slack-ops' },
    ];
    expect(ownedFirst(items).map((i) => i.id)).toEqual(['d', 'b', 'e', 'a', 'c']);
  });
});
