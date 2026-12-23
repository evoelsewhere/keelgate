/** Unit tests for the Connections list: a table on a desktop screen, cards on a narrow one. */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen } from '@testing-library/react';
import { renderWithProviders } from '@keelgate/test-utils';
import { ConnectionsPage } from './connections-page';
import { MOCK_CONNECTIONS } from './connections-mock-data';

const refresh = vi.fn();
vi.mock('next/navigation', () => ({
  useSearchParams: () => new URLSearchParams(),
  useRouter: () => ({ refresh }),
}));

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

describe('ConnectionsPage', () => {
  const page = (over: Partial<Parameters<typeof ConnectionsPage>[0]> = {}) =>
    renderWithProviders(<ConnectionsPage rows={MOCK_CONNECTIONS} error={null} {...over} />);
  const dialogOf = (name: string) => {
    fireEvent.click(screen.getByLabelText(`View details for ${name}`));
    return screen.getByRole('dialog', { name });
  };

  it('lists name, system, how many actions and who uses them', () => {
    setViewport(true);
    page();
    const headers = screen.getAllByRole('columnheader').map((h) => h.textContent?.trim());
    expect(headers).toEqual(['Name', 'System', 'Actions', 'Used by']);
    expect(screen.getByText('22 actions')).toBeVisible();
    expect(screen.getByText('GitHub App')).toBeVisible();
    expect(screen.getAllByText('Not used').length).toBeGreaterThan(0);
  });

  it('shows one row per connection on a narrow screen', () => {
    page();
    expect(screen.queryByRole('table')).toBeNull();
    expect(screen.getByLabelText('View details for github-example-org')).toHaveTextContent(
      '22 actions, used by 3 agents',
    );
    expect(screen.getByLabelText('View details for legacy-webhook')).toHaveTextContent(
      'No actions, not used',
    );
  });

  it('opens with who uses it, then the actions by resource', () => {
    page();
    const dialog = dialogOf('prod-cluster');
    const text = dialog.textContent!;
    expect(text.indexOf('Used by')).toBeLessThan(text.indexOf('4 actions'));
    expect(dialog).toHaveTextContent('Incident Responder');
    expect(dialog).toHaveTextContent('deploymentsread, write');
    expect(screen.queryByRole('searchbox', { name: 'Search actions' })).toBeNull();
  });

  it('searches the actions from twelve on', () => {
    page();
    const dialog = dialogOf('github-example-org');
    fireEvent.change(screen.getByRole('searchbox', { name: 'Search actions' }), {
      target: { value: 'secrets' },
    });
    expect(dialog).toHaveTextContent('secretsread, write');
    expect(dialog).not.toHaveTextContent('contents');
  });

  it('says that nothing can be granted on a connection with no actions', () => {
    page();
    expect(dialogOf('legacy-webhook')).toHaveTextContent('agents cannot be granted anything on it');
  });

  it('says the agents are not known rather than that none uses it', () => {
    page({ usedByError: 'The agents could not be read.' });
    expect(screen.getByLabelText('View details for legacy-webhook')).toHaveTextContent(
      'No actions',
    );
    expect(screen.queryByText(/not used/)).toBeNull();
    expect(dialogOf('prod-cluster')).toHaveTextContent('Not available');
  });

  it('says the list did not load, and offers to try again', () => {
    page({ rows: [], error: 'egress gateway unreachable (503).' });
    expect(screen.getByRole('alert')).toHaveTextContent('Connections did not load');
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(refresh).toHaveBeenCalled();
  });
});
