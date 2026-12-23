/**
 * Integration tests for the header of DashboardHeader in Integrations and Catalogs.
 *
 * An integration page shows the section and the integration's name. The Catalogs overview shows the section title; a skill page shows the section and the
 * skill's folder name, following the Agents detail pattern.
 *
 * `next/navigation` is mocked, so each test controls the path.
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { screen } from '@testing-library/react';
import { renderWithProviders } from '@keelgate/test-utils';
import { SidebarStateProvider } from './sidebar-state';
import { DashboardHeader } from './dashboard-header';
import { APP_ROUTES } from '@keelgate/lib/routing';

vi.mock('next/navigation', () => ({
  usePathname: vi.fn(),
}));

import { usePathname } from 'next/navigation';

function renderHeader(pathname: string) {
  vi.mocked(usePathname).mockReturnValue(pathname);
  return renderWithProviders(
    <SidebarStateProvider>
      <DashboardHeader />
    </SidebarStateProvider>,
  );
}

afterEach(() => {
  vi.mocked(usePathname).mockReset();
});

describe('DashboardHeader in Integrations', () => {
  it.each([
    [
      'an integration',
      APP_ROUTES.integrations.detail('github-example-org'),
      'Integrations',
      '/integrations',
    ],
    [
      'an MCP server',
      APP_ROUTES.mcpGateway.server('github-example-org'),
      'MCP servers',
      '/integrations?tab=mcp-servers',
    ],
  ])(
    'leads from the page of %s back to its section, with its name',
    (_page, path, section, href) => {
      renderHeader(path);

      expect(screen.getByRole('link', { name: section })).toHaveAttribute('href', href);
      expect(screen.getByText('github-example-org')).toBeInTheDocument();
    },
  );
});

describe('DashboardHeader on the pages GitHub returns to', () => {
  it.each([
    APP_ROUTES.integrations.githubCreated,
    APP_ROUTES.integrations.githubInstalled('a7a5f3c2-0b1f-4c61-9d8e-2f6f1c9b4d10'),
  ])('names %s for what it does', (path) => {
    renderHeader(path);

    expect(screen.getByText('Connect GitHub')).toBeInTheDocument();
  });
});

describe('DashboardHeader in Catalogs', () => {
  it('overview: shows "Catalogs" as the section title', () => {
    renderHeader('/catalogs');

    expect(screen.getByText('Catalogs')).toBeInTheDocument();
  });

  it('overview: has no Back link', () => {
    renderHeader('/catalogs');

    expect(screen.queryByRole('link', { name: 'Back' })).not.toBeInTheDocument();
  });

  it("skill page: shows the skill's folder name as the breadcrumb label", () => {
    renderHeader(APP_ROUTES.catalogs.skill('team-skills', 'skills/react-expert'));

    expect(screen.getByText('Catalogs')).toBeInTheDocument();
    expect(screen.getByText('react-expert')).toBeInTheDocument();
    expect(screen.queryByText('team-skills')).not.toBeInTheDocument();
  });
});

describe('DashboardHeader in Environments', () => {
  it.each([
    [APP_ROUTES.sandboxImages, 'Sandbox images'],
    [APP_ROUTES.teamServices, 'Your services'],
  ])('names %s as its heading does, not by its address', (path, name) => {
    renderHeader(path);

    expect(screen.getByText(name)).toBeInTheDocument();
  });
});
