/** Unit tests for the MCP server list and the config mode. */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen } from '@testing-library/react';
import { renderWithProviders } from '@keelgate/test-utils';
import { PreferencesProvider } from '../../_preferences/preferences-context';
import { PREFERENCE_DEFAULTS } from '../../_preferences/preferences.schema';
import { McpServersPage } from './mcp-servers-page';
import { CUSTOM, GITHUB, MOCK_SERVERS } from './mcp-mock-data';

vi.mock('next/navigation', () => ({ useRouter: () => ({ push, refresh }) }));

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

const push = vi.fn();
const refresh = vi.fn();

afterEach(() => {
  vi.restoreAllMocks();
  push.mockReset();
});

const page = (servers = MOCK_SERVERS, error: string | null = null) =>
  renderWithProviders(
    <PreferencesProvider initialPreferences={PREFERENCE_DEFAULTS}>
      <McpServersPage servers={servers} error={error} />
    </PreferencesProvider>,
  );
const press = (name: string | RegExp) => fireEvent.click(screen.getByRole('button', { name }));

describe('the MCP server list', () => {
  it('shows each server with its health in words, tools and who it acts as', () => {
    setViewport(true);
    page();
    const headers = screen.getAllByRole('columnheader').map((h) => h.textContent?.trim());
    expect(headers).toEqual(['Server', 'Health', 'Acts as', 'Tools']);
    expect(screen.getAllByText('Healthy')).toHaveLength(5);
    expect(screen.getByText('Stale')).toBeVisible();
    expect(screen.getByText('Last read 1d ago')).toBeVisible();
    expect(screen.getByText('Never read')).toBeVisible();
    expect(screen.getByText('You')).toBeVisible();
    fireEvent.click(screen.getByLabelText(`Open ${GITHUB.display_name}`));
    expect(push).toHaveBeenCalledWith('/mcp-gateway/github-example-org');
  });

  it('offers "Needs attention" only when a server does', () => {
    page();
    press(/^Needs attention/);
    expect(screen.getAllByRole('button', { name: /^Open / })).toHaveLength(2);
  });

  it('has no such filter while every server is healthy', () => {
    page([GITHUB]);
    expect(screen.queryByRole('button', { name: /^Needs attention/ })).toBeNull();
  });

  it('keeps cards as the second view, each a link to its server', () => {
    setViewport(true);
    page();
    press('Card view');
    expect(screen.queryByRole('table')).toBeNull();
    expect(screen.getByRole('link', { name: GITHUB.display_name })).toHaveAttribute(
      'href',
      '/mcp-gateway/github-example-org',
    );
    expect(screen.queryByText(/^mcp:/)).toBeNull();
  });

  it('is rows on a narrow screen, with no view toggle', () => {
    page();
    expect(screen.queryByRole('table')).toBeNull();
    expect(screen.queryByRole('button', { name: 'List view' })).toBeNull();
    expect(screen.getByLabelText(`Open ${GITHUB.display_name}`)).toHaveTextContent(
      '24 tools, acts as itself',
    );
  });

  it('links a server an Integration owns to that Integration, and no other', () => {
    page([GITHUB, CUSTOM]);
    const marks = screen.getAllByRole('link', { name: /^Open .*example-org$/ });
    expect(marks).toHaveLength(1);
    expect(marks[0]?.getAttribute('href')).toBe('/integrations/github-example-org');
  });

  it('finds a server by the Integration that owns it', () => {
    page([GITHUB, { ...CUSTOM, integration: 'ops-workspace' }]);
    fireEvent.change(screen.getByPlaceholderText('Search servers…'), {
      target: { value: 'ops-workspace' },
    });
    expect(screen.getByText(CUSTOM.display_name)).toBeVisible();
    expect(screen.queryByText(GITHUB.display_name)).toBeNull();
  });

  it('says the list did not load, and offers to try again', () => {
    page([], 'Failed to load MCP servers');
    expect(screen.getByRole('alert')).toHaveTextContent('MCP servers did not load');
    press('Try again');
    expect(refresh).toHaveBeenCalled();
  });
});

describe('building a client config', () => {
  it('has no checkboxes until it is asked for', () => {
    page();
    expect(screen.queryByRole('checkbox')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Show config' })).toBeNull();
  });

  it('counts the chosen servers and shows their config', () => {
    page();
    press('Build client config');
    expect(screen.getByRole('button', { name: 'Show config' })).toBeDisabled();
    fireEvent.click(screen.getByRole('checkbox', { name: `Choose ${GITHUB.display_name}` }));
    fireEvent.click(
      screen.getByLabelText(`Choose ${MOCK_SERVERS[0]!.display_name}`, {
        selector: '[role="button"]',
      }),
    );
    expect(screen.getByRole('status')).toHaveTextContent('2 servers chosen');
    expect(push).not.toHaveBeenCalled();
    press('Show config');
    const dialog = screen.getByRole('dialog');
    expect(dialog).toHaveTextContent(GITHUB.display_name);
    expect(dialog).toHaveTextContent(MOCK_SERVERS[0]!.display_name);
  });

  it('drops the checkboxes and the choice on Cancel', () => {
    page();
    press('Build client config');
    fireEvent.click(screen.getByRole('checkbox', { name: `Choose ${GITHUB.display_name}` }));
    press('Cancel');
    expect(screen.queryByRole('checkbox')).toBeNull();
    press('Build client config');
    expect(screen.getByRole('status')).toHaveTextContent('0 servers chosen');
  });
});
