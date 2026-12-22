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
