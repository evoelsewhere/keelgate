/** Unit tests for the MCP server detail's trust card. */
import { describe, expect, it } from 'vitest';
import { screen } from '@testing-library/react';
import { renderWithProviders } from '@keelgate/test-utils';
import { McpServerDetailPage } from './mcp-server-detail-page';
import { fireEvent } from '@testing-library/react';
import { GITHUB, GITHUB_TOOLS, SLACK } from './mcp-mock-data';

describe('McpServerDetailPage trust card', () => {
  it("says an Integration's server mints its credential from the Integration's connection", () => {
    renderWithProviders(
      <McpServerDetailPage serverSlug={GITHUB.name} server={GITHUB} tools={[]} error={null} />,
    );
    expect(screen.getByText('Credential from')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Open github-example-org' })).toHaveAttribute(
      'href',
      '/integrations/github-example-org',
    );
  });

  it('says nothing of an Integration for a standalone server', () => {
    renderWithProviders(
      <McpServerDetailPage serverSlug={SLACK.name} server={SLACK} tools={[]} error={null} />,
    );
    expect(screen.queryByText('Credential from')).toBeNull();
  });
});

describe('McpServerDetailPage tools', () => {
  it('shows the first tools of a long domain and the rest on request', () => {
    renderWithProviders(
      <McpServerDetailPage
        serverSlug={GITHUB.name}
        server={GITHUB}
        tools={GITHUB_TOOLS}
        error={null}
      />,
    );
    const showAll = screen.getAllByRole('button', { name: /^Show all \d+ tools$/ })[0]!;
    expect(showAll).toHaveAttribute('aria-expanded', 'false');
    const before = screen.getAllByText(/^[a-z]+\.[a-z_]+$/).length;
    fireEvent.click(showAll);
    expect(screen.getAllByText(/^[a-z]+\.[a-z_]+$/).length).toBeGreaterThan(before);
    expect(screen.getByRole('button', { name: 'Show fewer tools' })).toHaveAttribute(
      'aria-expanded',
      'true',
    );
  });

  it('says so when no tools have been introspected', () => {
    renderWithProviders(
      <McpServerDetailPage serverSlug={SLACK.name} server={SLACK} tools={[]} error={null} />,
    );
    expect(screen.getByText('No tools yet')).toBeVisible();
  });
});
