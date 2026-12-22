/** Unit tests for the Connections list: a table on a desktop screen, cards on a narrow one. */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen } from '@testing-library/react';
import { renderWithProviders } from '@keelgate/test-utils';
import { ConnectionsPage } from './connections-page';
import { MOCK_CONNECTIONS } from './connections-mock-data';

vi.mock('next/navigation', () => ({ useSearchParams: () => new URLSearchParams() }));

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
  it('shows the connections as a table with its columns on a desktop screen', () => {
    setViewport(true);
    renderWithProviders(<ConnectionsPage rows={MOCK_CONNECTIONS} error={null} />);
    expect(screen.getByRole('table')).toBeVisible();
    expect(screen.getByText('Grantable actions')).toBeVisible();
  });

  it('shows one card per connection on a narrow screen, with how many agents use it', () => {
    renderWithProviders(<ConnectionsPage rows={MOCK_CONNECTIONS} error={null} />);
    expect(screen.queryByRole('table')).toBeNull();
    const card = screen.getByRole('button', { name: 'View details for github-example-org' });
    expect(card).toHaveTextContent('3 agents');
    expect(card).toHaveTextContent('22 actions');
    expect(
      screen.getByRole('button', { name: 'View details for legacy-webhook' }),
    ).toHaveTextContent('Not attached');
  });

  it('searches the cards, and opens the whole record from one', () => {
    renderWithProviders(<ConnectionsPage rows={MOCK_CONNECTIONS} error={null} />);
    fireEvent.change(screen.getByPlaceholderText('Search connections…'), {
      target: { value: 'kubernetes' },
    });
    expect(screen.queryByLabelText('View details for linear-product')).toBeNull();

    fireEvent.click(screen.getByLabelText('View details for prod-cluster'));
    const dialog = screen.getByRole('dialog', { name: 'prod-cluster' });
    expect(dialog).toHaveTextContent('Grantable actions (4)');
    expect(dialog).toHaveTextContent('Incident Responder');
  });
});
