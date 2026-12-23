/** Unit tests for the Routes page: a table where it fits, a searchable list of rows where not. */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen } from '@testing-library/react';
import { renderWithProviders } from '@keelgate/test-utils';
import { PreferencesProvider } from '../../_preferences/preferences-context';
import { PREFERENCE_DEFAULTS } from '../../_preferences/preferences.schema';
import { RoutesTab } from './routes-tab';
import { ROUTE_REGISTRATIONS } from './policy-mock-data';

const refresh = vi.fn();
vi.mock('next/navigation', () => ({ useRouter: () => ({ refresh }) }));

/** jsdom has no layout, so the test says whether a table fits. */
function setViewport(wide: boolean) {
  vi.spyOn(window, 'matchMedia').mockImplementation(
    (query) =>
      ({
        matches: wide,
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

const page = (registrations = ROUTE_REGISTRATIONS, error: string | null = null) =>
  renderWithProviders(
    <PreferencesProvider initialPreferences={PREFERENCE_DEFAULTS}>
      <RoutesTab initialRegistrations={registrations} initialError={error} />
    </PreferencesProvider>,
  );

const first = ROUTE_REGISTRATIONS[0]!.routes[0]!;

afterEach(() => vi.restoreAllMocks());

describe('RoutesTab', () => {
  it('lists service, method, path and scope as a table', () => {
    setViewport(true);
    page();
    const headers = screen.getAllByRole('columnheader').map((h) => h.textContent?.trim());
    expect(headers).toEqual(['Service', 'Method', 'Path', 'Scope']);
    expect(
      screen.getAllByRole('button', { name: `Copy the scope ${first.required_scope}` }).length,
    ).toBeGreaterThan(0);
  });

  it('shows rows on a narrow screen, with the path and the scope in full, and searches them', () => {
    setViewport(false);
    page();
    expect(screen.queryByRole('table')).toBeNull();
    expect(screen.getAllByText(first.path_prefix).length).toBeGreaterThan(0);
    expect(screen.getAllByText(first.required_scope).length).toBeGreaterThan(0);

    fireEvent.change(screen.getByRole('searchbox', { name: 'Search routes…' }), {
      target: { value: 'no-such-route' },
    });
    expect(screen.getByText('No routes match')).toBeVisible();
  });

  it('says so when no service has registered routes', () => {
    page([]);
    expect(screen.getByText('No routes yet')).toBeVisible();
  });

  it('says the routes did not load, and reads them again', () => {
    page([], 'policy-service unavailable (503)');
    expect(screen.getByRole('alert')).toHaveTextContent('Routes did not load');
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(refresh).toHaveBeenCalled();
  });
});
