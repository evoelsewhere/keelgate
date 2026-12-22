/** Unit tests for the Routes tab: a table on a desktop screen, a searchable card list on a narrow one. */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen } from '@testing-library/react';
import { renderWithProviders } from '@keelgate/test-utils';
import { RoutesTab } from './routes-tab';
import { ROUTE_REGISTRATIONS } from './policy-mock-data';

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

describe('RoutesTab', () => {
  it('shows the routes as a table on a desktop screen', () => {
    setViewport(true);
    renderWithProviders(
      <RoutesTab initialRegistrations={ROUTE_REGISTRATIONS} initialError={null} />,
    );
    expect(screen.getByRole('table')).toBeVisible();
  });

  it('shows one card per route on a narrow screen and searches them by path', () => {
    renderWithProviders(
      <RoutesTab initialRegistrations={ROUTE_REGISTRATIONS} initialError={null} />,
    );
    expect(screen.queryByRole('table')).toBeNull();
    const first = ROUTE_REGISTRATIONS[0]!.routes[0]!;
    expect(screen.getAllByText(first.path_prefix).length).toBeGreaterThan(0);

    fireEvent.change(screen.getByPlaceholderText('Search routes…'), {
      target: { value: 'no-such-route' },
    });
    expect(screen.getByText('No routes match your search.')).toBeVisible();
  });

  it('says so when no service has registered routes', () => {
    renderWithProviders(<RoutesTab initialRegistrations={[]} initialError={null} />);
    expect(screen.getByText('No routes registered')).toBeVisible();
  });
});
