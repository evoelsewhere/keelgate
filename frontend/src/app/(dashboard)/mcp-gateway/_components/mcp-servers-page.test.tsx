/** Unit tests for the MCP servers list's cards and selection tray. */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen } from '@testing-library/react';
import { renderWithProviders } from '@keelgate/test-utils';
import { McpServersPage } from './mcp-servers-page';
import { CUSTOM, GITHUB, MOCK_SERVERS } from './mcp-mock-data';

vi.mock('next/navigation', () => ({ useRouter: () => ({ push: vi.fn() }) }));

/** `matchMedia` answers `(min-width: 768px)` with `desktop`; jsdom has no layout, so the test picks the width. */
function setViewport(desktop: boolean) {
  vi.spyOn(window, 'matchMedia').mockImplementation(
    (query) =>
      ({
        matches: desktop,
        media: query,
        onchange: null,
        addEventListener: () => {},
        removeEventListener: () => {},
        addListener: () => {},
        removeListener: () => {},
        dispatchEvent: () => false,
      }) as MediaQueryList,
  );
}

afterEach(() => vi.restoreAllMocks());

describe('McpServersPage', () => {
  it('leads with how many servers are in each health state', () => {
    renderWithProviders(<McpServersPage servers={MOCK_SERVERS} error={null} />);
    const summary = screen.getByText(/^7 servers, /).closest('[data-slot="mcp-health-summary"]');
    expect(summary).toHaveTextContent('5 healthy');
    expect(summary).toHaveTextContent('1 stale');
    expect(summary).toHaveTextContent('1 unknown');
  });

  it('names the state of a server that is not healthy on its card', () => {
    renderWithProviders(<McpServersPage servers={MOCK_SERVERS} error={null} />);
    expect(screen.getAllByText('Stale').length).toBe(1);
    expect(screen.getAllByText('Unknown').length).toBe(1);
  });

  it('is cards only on a narrow screen: no table and no view toggle', () => {
    renderWithProviders(<McpServersPage servers={MOCK_SERVERS} error={null} />);
    expect(screen.queryByRole('table')).toBeNull();
    expect(screen.queryByRole('button', { name: 'List view' })).toBeNull();
  });

  it('offers the table on a desktop screen', () => {
    setViewport(true);
    renderWithProviders(<McpServersPage servers={MOCK_SERVERS} error={null} />);
    fireEvent.click(screen.getByRole('button', { name: 'List view' }));
    expect(screen.getByRole('table')).toBeVisible();
    expect(screen.getAllByLabelText(`Open ${GITHUB.display_name}`).length).toBeGreaterThan(0);
  });

  it('separates the card footer facts by layout, not a mid-dot', () => {
    const { container } = renderWithProviders(
      <McpServersPage servers={[GITHUB, CUSTOM]} error={null} />,
    );
    expect(screen.getByText('Never synced')).toBeVisible();
    expect(screen.getAllByText(/^Synced /)).toHaveLength(1);
    expect(container.textContent).not.toContain('·');
  });

  it('builds a config from the selection tray only', () => {
    renderWithProviders(<McpServersPage servers={[GITHUB]} error={null} />);
    expect(screen.queryByRole('button', { name: /Build config/ })).not.toBeInTheDocument();

    fireEvent.click(screen.getByLabelText(`Select ${GITHUB.display_name}`));
    expect(screen.getByRole('button', { name: /Build config/ })).toBeVisible();
    expect(screen.getByText('1 selected')).toBeVisible();
  });

  it('links a server an Integration owns to that Integration, and no other', () => {
    renderWithProviders(<McpServersPage servers={[GITHUB, CUSTOM]} error={null} />);
    const marks = screen.getAllByRole('link', { name: /^Open .*example-org$/ });
    expect(marks).toHaveLength(1);
    expect(marks[0]?.getAttribute('href')).toBe('/integrations/github-example-org');
  });

  it('finds a server by the Integration that owns it', () => {
    const owned = { ...CUSTOM, integration: 'ops-workspace' };
    renderWithProviders(<McpServersPage servers={[GITHUB, owned]} error={null} />);
    fireEvent.change(screen.getByPlaceholderText('Search servers…'), {
      target: { value: 'ops-workspace' },
    });
    expect(screen.getByText(CUSTOM.display_name)).toBeVisible();
    expect(screen.queryByText(GITHUB.display_name)).toBeNull();
  });
});
