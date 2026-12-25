import { useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import type { ConnectionCatalogEntry, Connector } from '@keelgate/shared/api';

import { ConnectionCards, ownedFirst } from './connection-cards';

const AVAILABLE = [
  { name: 'github', adapter: 'github_app', actions: ['issues:read'], baseline: [] },
] as unknown as ConnectionCatalogEntry[];

describe('ConnectionCards rows', () => {
  it('grants every action from anywhere on the row, and opens from the chevron', () => {
    const onChange = vi.fn();
    render(<ConnectionCards available={AVAILABLE} value={[]} onChange={onChange} />);
    fireEvent.click(screen.getByText('GitHub App'));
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

describe('ConnectionCards with a connection that is gone', () => {
  const kept: Connector = { connection: 'github', actions: ['issues:read'] };
  const jira: Connector = { connection: 'jira', actions: ['read'] };
  const linear: Connector = { connection: 'linear', actions: ['issue:read', 'issue:write'] };

  it('names it, and removes it alone', () => {
    const onChange = vi.fn();
    render(<ConnectionCards available={AVAILABLE} value={[kept, jira]} onChange={onChange} />);
    expect(screen.getByText('1 granted connection no longer exists.')).toBeInTheDocument();
    expect(screen.getByText('jira')).toBeInTheDocument();
    expect(onChange).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'Remove it' }));
    expect(onChange).toHaveBeenCalledExactlyOnceWith([kept]);
  });

  it('counts several, and removes them together', () => {
    const onChange = vi.fn();
    render(
      <ConnectionCards available={AVAILABLE} value={[jira, kept, linear]} onChange={onChange} />,
    );
    expect(screen.getByText('2 granted connections no longer exist.')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Remove them' }));
    expect(onChange).toHaveBeenCalledExactlyOnceWith([kept]);
  });

  it('says so in a tenant with no connection left', () => {
    render(<ConnectionCards available={[]} value={[jira]} onChange={vi.fn()} />);
    expect(screen.getByText('1 granted connection no longer exists.')).toBeInTheDocument();
    expect(screen.getByText(/No connections are registered/)).toBeInTheDocument();
  });

  it('says nothing while every granted connection exists', () => {
    render(<ConnectionCards available={AVAILABLE} value={[kept]} onChange={vi.fn()} />);
    expect(screen.queryByText(/no longer exist/)).toBeNull();
    expect(screen.queryByRole('button', { name: /^Remove/ })).toBeNull();
  });
});

describe('ConnectionCards with an Integration connection', () => {
  const MIXED: ConnectionCatalogEntry[] = [
    { name: 'billing-api', adapter: 'apikey', actions: ['read'], baseline: [] },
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
      'Grant all billing-api actions',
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

describe('ConnectionCards under Selected repositories', () => {
  const LIMITED = [
    {
      name: 'github',
      adapter: 'github_app',
      actions: ['issues:read'],
      baseline: [],
      qualifier: { name: 'repository' },
    },
  ] as unknown as ConnectionCatalogEntry[];

  function Form({ start, seen }: { start: Connector[]; seen: (value: Connector[]) => void }) {
    const [value, setValue] = useState(start);
    return (
      <ConnectionCards
        available={LIMITED}
        value={value}
        onChange={(next) => {
          seen(next);
          setValue(next);
        }}
      />
    );
  }
  const open = () => fireEvent.click(screen.getByRole('button', { name: 'Expand github actions' }));
  const grant = { connection: 'github', actions: ['issues:read'] };

  it('tells an empty selection from all repositories', () => {
    const seen = vi.fn();
    render(<Form start={[grant]} seen={seen} />);
    open();
    fireEvent.click(screen.getByRole('radio', { name: 'Selected repositories' }));
    expect(seen).toHaveBeenLastCalledWith([{ ...grant, resources: [] }]);
    expect(screen.getByText('Add at least one repository.')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('radio', { name: 'All repositories' }));
    expect(seen).toHaveBeenLastCalledWith([grant]);
  });

  it('stays on Selected when the last repository is removed', () => {
    const seen = vi.fn();
    render(<Form start={[{ ...grant, resources: ['widgets'] }]} seen={seen} />);
    open();
    fireEvent.click(screen.getByRole('button', { name: 'Remove repository widgets' }));
    expect(seen).toHaveBeenLastCalledWith([{ ...grant, resources: [] }]);
    expect(screen.getByRole('radio', { name: 'Selected repositories' })).toBeChecked();
  });

  it('takes a name that was typed and left without Enter', () => {
    const seen = vi.fn();
    render(<Form start={[{ ...grant, resources: [] }]} seen={seen} />);
    open();
    const field = screen.getByLabelText('Add a repository to github');
    fireEvent.change(field, { target: { value: 'Widgets' } });
    fireEvent.blur(field);
    expect(seen).toHaveBeenLastCalledWith([{ ...grant, resources: ['widgets'] }]);
  });

  it('keeps the repositories when every action is unticked and ticked again', () => {
    const seen = vi.fn();
    render(<Form start={[{ ...grant, resources: ['widgets'] }]} seen={seen} />);
    const all = () => screen.getByRole('checkbox', { name: 'Grant all github actions' });
    fireEvent.click(all());
    expect(seen).toHaveBeenLastCalledWith([]);
    fireEvent.click(all());
    expect(seen).toHaveBeenLastCalledWith([{ ...grant, resources: ['widgets'] }]);
  });
});
