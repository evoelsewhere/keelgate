import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { GrantedSummary } from './granted-summary';

const CATALOG = [
  {
    server_slug: 'github',
    tenant_id: '',
    tool_name: 'repo.read',
    description: '',
    scope: 'mcp:github:repo:read:use',
  },
];
const GONE = 'mcp:github:repo:delete:use';

function show(granted: string[], loaded = true) {
  const onChange = vi.fn();
  render(
    <GrantedSummary
      catalog={loaded ? CATALOG : []}
      loaded={loaded}
      granted={granted}
      onChange={onChange}
    />,
  );
  return onChange;
}

describe('GrantedSummary', () => {
  it('says that a granted tool is gone, names it and removes only it', async () => {
    const onChange = show(['mcp:github:repo:read:use', GONE]);

    expect(screen.getByText('1 server, 1 tool granted')).toBeInTheDocument();
    expect(
      screen.getByText('1 granted tool is no longer offered by its server.'),
    ).toBeInTheDocument();
    expect(screen.getByText(GONE)).toBeInTheDocument();

    await userEvent.click(screen.getByRole('button', { name: 'Remove it' }));
    expect(onChange).toHaveBeenCalledWith(['mcp:github:repo:read:use']);
  });

  it('does not say that nothing is granted when every grant is gone', () => {
    show([GONE, 'mcp:github:repo:fork:use']);

    expect(screen.queryByText('No tools granted yet')).not.toBeInTheDocument();
    expect(
      screen.getByText('2 granted tools are no longer offered by their servers.'),
    ).toBeInTheDocument();
  });

  it('claims nothing is missing before the catalogue has loaded', () => {
    show(['mcp:github:repo:read:use', GONE], false);

    expect(screen.getByText('1 server, 2 tools granted')).toBeInTheDocument();
    expect(screen.queryByText(/no longer offered/)).not.toBeInTheDocument();
  });

  it('says when nothing is granted', () => {
    show([]);

    expect(screen.getByText('No tools granted yet')).toBeInTheDocument();
  });
});
