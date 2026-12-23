/** Unit tests for one MCP server's page. */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, within } from '@testing-library/react';
import { renderWithProviders } from '@keelgate/test-utils';
import { McpServerDetailPage } from './mcp-server-detail-page';
import { GITHUB, GITHUB_TOOLS, POSTGRES, SLACK, SLACK_TOOLS } from './mcp-mock-data';

const refresh = vi.fn();
vi.mock('next/navigation', () => ({ useRouter: () => ({ refresh }) }));

const page = (server = GITHUB, tools = GITHUB_TOOLS) =>
  renderWithProviders(
    <McpServerDetailPage serverSlug={server.name} server={server} tools={tools} error={null} />,
  );

/** The order in which the sections of the page read. */
const sections = () => screen.getAllByRole('heading', { level: 2 }).map((h) => h.textContent ?? '');

afterEach(() => vi.clearAllMocks());

describe('the server page', () => {
  it('heads with health, identity facts and a way to connect', () => {
    page();
    expect(screen.getByRole('heading', { level: 1, name: 'GitHub example-org' })).toBeVisible();
    expect(screen.getByText('Healthy')).toBeVisible();
    expect(screen.getByText('Tenant server')).toBeVisible();
    expect(screen.getByRole('button', { name: 'Copy Slug' })).toBeVisible();
    expect(screen.getByText('Itself, with its own credential')).toBeVisible();
    expect(screen.getByText(`mcp:${GITHUB.name}:use`)).toBeVisible();
  });

  it('puts Connect first on a narrow screen', () => {
    page();
    expect(sections()).toEqual(['Connect a client', 'Tools 24', 'About this server']);
  });

  it('keeps the groups folded when there are more than three, and searches across them', () => {
    page();
    expect(screen.queryByText('repos.get_file')).toBeNull();
    fireEvent.change(screen.getByRole('searchbox', { name: 'Search tools' }), {
      target: { value: 'get_file' },
    });
    expect(screen.getByText('repos.get_file')).toBeVisible();
    expect(screen.queryByText('issues')).toBeNull();
  });

  it('gives a tool’s scope when its row is opened, ready to copy', () => {
    page(SLACK, SLACK_TOOLS);
    const row = screen.getByRole('button', { name: /^chat\.post_message/ });
    expect(row).toHaveAttribute('aria-expanded', 'false');
    expect(screen.queryByText('mcp:slack:chat:post_message:use')).toBeNull();
    fireEvent.click(row);
    expect(screen.getByText('mcp:slack:chat:post_message:use')).toBeVisible();
    expect(
      screen.getByRole('button', { name: 'Copy the scope of chat.post_message' }),
    ).toBeVisible();
  });

  it('has no search for a handful of tools', () => {
    page(SLACK, SLACK_TOOLS);
    expect(screen.queryByRole('searchbox')).toBeNull();
  });

  it('says what a stale server means, and when it was last read where it has no tools', () => {
    page({ ...POSTGRES, tool_count: 0 }, []);
    expect(screen.getByRole('alert')).toHaveTextContent('a call may fail');
    const tools = screen.getByRole('heading', { name: 'Tools' }).parentElement!;
    expect(within(tools).getByText('No tools')).toBeVisible();
    expect(within(tools).getByText(/^Last read /)).toBeVisible();
  });

  it('says a server is not found, and one that did not load can be tried again', () => {
    renderWithProviders(
      <McpServerDetailPage serverSlug="jira" server={null} tools={[]} error={null} />,
    );
    expect(screen.getByText('Server not found')).toBeVisible();
    expect(screen.getByRole('link', { name: 'All MCP servers' })).toHaveAttribute(
      'href',
      '/integrations?tab=mcp-servers',
    );
  });

  it('offers to try again when the server did not load', () => {
    renderWithProviders(
      <McpServerDetailPage
        serverSlug="x"
        server={null}
        tools={[]}
        error="Failed to load the MCP server"
      />,
    );
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(refresh).toHaveBeenCalled();
  });
});
