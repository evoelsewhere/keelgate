import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import type { McpCatalogTool, McpServer } from '@keelgate/shared/api';
import { McpToolTree } from './mcp-tool-tree';

const server = (name: string, integration?: string): McpServer => ({
  name,
  display_name: name,
  description: '',
  transport: 'streamable-http',
  caller_identity: 'none',
  endpoint: '',
  global: false,
  ...(integration && { integration }),
  tool_count: 1,
  domains: [],
  last_synced: '',
  status: 'healthy',
});

const tool = (slug: string): McpCatalogTool => ({
  tenant_id: 't',
  server_slug: slug,
  tool_name: 'issues.list',
  scope: `mcp:${slug}:issues.list:use`,
  description: '',
});

describe('McpToolTree rows', () => {
  it('grants every tool from the row, and says in words when the tools are old', () => {
    const onChange = vi.fn();
    render(
      <McpToolTree
        servers={[{ ...server('alpha'), status: 'stale' }]}
        catalog={[tool('alpha')]}
        granted={[]}
        onChange={onChange}
      />,
    );
    expect(screen.getByText('Not synced recently')).toBeInTheDocument();
    fireEvent.click(screen.getByText('mcp:alpha:use'));
    expect(onChange).toHaveBeenCalledWith(['mcp:alpha:issues.list:use']);
  });
});

describe('McpToolTree opened list', () => {
  const open = (granted: string[] = [], onChange = vi.fn()) => {
    render(
      <McpToolTree
        servers={[server('alpha')]}
        catalog={[{ ...tool('alpha'), description: 'Lists the issues of a repository.' }]}
        granted={granted}
        onChange={onChange}
      />,
    );
    fireEvent.click(screen.getByRole('button', { name: 'Expand alpha tools' }));
    return onChange;
  };

  it('grants a tool from anywhere on its row, and writes the scope in full', () => {
    const onChange = open();
    expect(screen.getByText('mcp:alpha:issues.list:use')).toBeInTheDocument();
    fireEvent.click(screen.getByText('Lists the issues of a repository.'));
    expect(onChange).toHaveBeenCalledWith(['mcp:alpha:issues.list:use']);
  });

  it('counts what is granted in words', () => {
    open();
    expect(screen.getByText('0 of 1')).toBeInTheDocument();
  });

  it('opens a long description from a button, without granting the tool', () => {
    vi.spyOn(HTMLElement.prototype, 'scrollHeight', 'get').mockReturnValue(120);
    vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockReturnValue(40);
    const onChange = open();
    const more = screen.getByRole('button', { name: 'More about issues.list' });
    expect(more).toHaveAttribute('aria-expanded', 'false');
    fireEvent.click(more);
    expect(screen.getByRole('button', { name: 'Less about issues.list' })).toHaveAttribute(
      'aria-expanded',
      'true',
    );
    expect(onChange).not.toHaveBeenCalled();
    vi.restoreAllMocks();
  });
});

describe('McpToolTree with an Integration server', () => {
  it('lists the Integration server first, labelled with where it comes from', () => {
    render(
      <McpToolTree
        servers={[server('alpha'), server('github-example-org', 'github-example-org')]}
        catalog={[tool('alpha'), tool('github-example-org')]}
        granted={[]}
        onChange={vi.fn()}
      />,
    );
    const grants = screen.getAllByRole('checkbox', { name: /^Grant all .* tools$/ });
    expect(grants.map((c) => c.getAttribute('aria-label'))).toEqual([
      'Grant all github-example-org tools',
      'Grant all alpha tools',
    ]);
    expect(screen.getByText('from github-example-org')).toBeTruthy();
  });
});

describe('McpToolTree group grants', () => {
  const scoped = (name: string): McpCatalogTool => ({
    tenant_id: 't',
    server_slug: 'alpha',
    tool_name: name,
    scope: `mcp:alpha:${name.replaceAll('.', ':')}:use`,
    description: '',
  });
  const CATALOG = [scoped('repo.read'), scoped('repo.write'), scoped('search')];

  const show = (granted: string[]) => {
    const onChange = vi.fn();
    render(
      <McpToolTree
        servers={[server('alpha')]}
        catalog={CATALOG}
        granted={granted}
        onChange={onChange}
      />,
    );
    fireEvent.click(screen.getByRole('button', { name: 'Expand alpha tools' }));
    return onChange;
  };
  const box = (name: string) => screen.getByRole('checkbox', { name });

  it('shows the tools of a group grant as granted, says by what, and locks them', () => {
    const onChange = show(['mcp:alpha:repo:use']);

    expect(box('Grant repo.read')).toBeChecked();
    expect(box('Grant repo.read')).toBeDisabled();
    expect(box('Grant search')).not.toBeChecked();
    expect(screen.getByText('2 of 3 tools')).toBeInTheDocument();
    expect(screen.getByText('2 of 2')).toBeInTheDocument();
    expect(screen.getAllByText('Granted by mcp:alpha:repo:use').length).toBeGreaterThan(0);
    fireEvent.click(screen.getByText('repo.read'));
    expect(onChange).not.toHaveBeenCalled();
  });

  it('removes a group grant itself, leaving the single grants as they were', () => {
    const onChange = show(['mcp:alpha:repo:use', 'mcp:alpha:repo:read:use']);

    fireEvent.click(screen.getByRole('button', { name: 'Remove grant mcp:alpha:repo:use' }));

    expect(onChange).toHaveBeenCalledWith(['mcp:alpha:repo:read:use']);
  });

  it('grants and clears only the tools no group covers', () => {
    const onChange = show(['mcp:alpha:repo:use']);

    fireEvent.click(box('Grant all alpha tools'));

    expect(onChange).toHaveBeenCalledWith(['mcp:alpha:repo:use', 'mcp:alpha:search:use']);
  });

  it('locks a whole server that one grant covers, with the grant removable from its row', () => {
    const onChange = vi.fn();
    render(
      <McpToolTree
        servers={[server('alpha')]}
        catalog={CATALOG}
        granted={['mcp:alpha:use']}
        onChange={onChange}
      />,
    );

    expect(screen.getByText('All 3 tools')).toBeInTheDocument();
    expect(box('Grant all alpha tools')).toBeDisabled();
    fireEvent.click(screen.getByRole('button', { name: 'Remove grant mcp:alpha:use' }));
    expect(onChange).toHaveBeenCalledWith([]);
  });
});
