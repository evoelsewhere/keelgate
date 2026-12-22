import { afterEach, describe, expect, it, vi } from 'vitest';
import { screen } from '@testing-library/react';
import { renderWithProviders } from '@keelgate/test-utils';
import { OverviewTab } from './overview-tab';
import { RECENT_GRANTS, STATS, STATS_EMPTY, VOCABULARY } from './policy-mock-data';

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

it.each([
  { states: [], header: 'No Bundles' },
  { states: ['current'], header: 'Bundles Current' },
  { states: ['stale'], header: 'Bundle Stale' },
  { states: ['current', 'pending'], header: 'Bundle Status Unknown' },
  { states: ['pending', 'failing'], header: 'Bundle Failing' },
  { states: ['failing', 'denied'], header: 'Bundle Denied' },
])('reports $header for $states', ({ states, header }) => {
  const tenants = states.map((status, index) => ({ tenant_id: String(index), status }));
  renderWithProviders(
    <OverviewTab
      stats={{ ...STATS_EMPTY, bundles: { tenants } }}
      recentGrants={[]}
      roles={[]}
      vocabulary={[]}
      routes={[]}
    />,
  );
  expect(screen.getByText(header)).toBeVisible();
  for (const status of states) expect(screen.getByText(status)).toBeVisible();
});

describe('OverviewTab layouts', () => {
  const render = () =>
    renderWithProviders(
      <OverviewTab
        stats={STATS}
        recentGrants={RECENT_GRANTS}
        roles={[]}
        vocabulary={VOCABULARY}
        routes={[]}
      />,
    );

  it('leads with the bundle status and the scope coverage figure', () => {
    render();
    const headings = screen.getAllByRole('heading').map((h) => h.textContent);
    expect(headings.indexOf('Bundle Status')).toBeGreaterThanOrEqual(0);
    expect(headings.indexOf('Bundle Status')).toBeLessThan(headings.indexOf('Recent grants'));
    expect(screen.getByText(/^\d+%$/)).toBeVisible();
  });

  it('lists recent grants as a table on a desktop screen', () => {
    setViewport(true);
    render();
    expect(screen.getByRole('table')).toBeVisible();
  });

  it('lists recent grants as cards on a narrow screen', () => {
    render();
    expect(screen.queryByRole('table')).toBeNull();
    // A long principal ID shows its distinguishing end.
    expect(
      screen.getAllByText(RECENT_GRANTS[0]!.principal_id.split('/').pop()!).length,
    ).toBeGreaterThan(0);
  });
});
