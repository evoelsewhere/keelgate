import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, within } from '@testing-library/react';
import { renderWithProviders } from '@keelgate/test-utils';
import { VIEWPORT, setViewportWidth } from '@keelgate/test-utils/viewport';
import { OverviewTab, type RecentGrants } from './overview-tab';
import {
  PAT_ATTRIBUTION,
  RECENT_GRANTS,
  ROUTE_REGISTRATIONS,
  SOURCE_ATTRIBUTION,
  STATS,
  STATS_DENIED,
  STATS_EMPTY,
  STATS_FAILING,
  USER_ATTRIBUTION,
  VOCABULARY,
} from './policy-mock-data';

const refresh = vi.fn();
vi.mock('next/navigation', async (original) => ({
  ...(await original<typeof import('next/navigation')>()),
  useRouter: () => ({ refresh }),
}));

const RECENT: RecentGrants = {
  grants: RECENT_GRANTS,
  patAttribution: PAT_ATTRIBUTION,
  userAttribution: USER_ATTRIBUTION,
  sourceAttribution: SOURCE_ATTRIBUTION,
};

function render(props: Partial<Parameters<typeof OverviewTab>[0]> = {}) {
  renderWithProviders(
    <OverviewTab
      stats={STATS}
      recent={RECENT}
      vocabulary={VOCABULARY}
      routes={ROUTE_REGISTRATIONS}
      {...props}
    />,
  );
}

afterEach(() => vi.restoreAllMocks());

it.each([
  { states: [], word: 'Unknown' },
  { states: ['current'], word: 'Live' },
  { states: ['stale'], word: 'Changes not live' },
  { states: ['failing'], word: 'Changes not live' },
  { states: ['current', 'pending'], word: 'Unknown' },
  { states: ['failing', 'denied'], word: 'Refusing all requests' },
])('says $word for $states', ({ states, word }) => {
  const tenants = states.map((status, index) => ({ tenant_id: String(index), status }));
  render({ stats: { ...STATS_EMPTY, bundles: { tenants } } });
  expect(screen.getAllByText(word)[0]).toBeVisible();
});

describe('a policy that is not live', () => {
  it('says first that every request is refused', () => {
    render({ stats: STATS_DENIED });
    const alert = screen.getByRole('alert');
    expect(alert).toHaveTextContent('Every request is refused');
    const figures = screen.getByLabelText('Policy figures');
    expect(alert.compareDocumentPosition(figures) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it('says that the last good policy still decides', () => {
    render({ stats: STATS_FAILING });
    expect(screen.getByRole('alert')).toHaveTextContent(
      /Recent changes are not live yet.*Requests are still decided by the policy built on/,
    );
  });

  it('shows no warning while live', () => {
    render();
    expect(screen.queryByRole('alert')).toBeNull();
  });
});

describe('OverviewTab', () => {
  beforeEach(() => setViewportWidth(VIEWPORT.desktop));

  it('leads to Evaluate and to the pages behind the figures', () => {
    render();
    expect(screen.getByRole('link', { name: 'Check access' })).toHaveAttribute(
      'href',
      '/policy/evaluate',
    );
    for (const [name, href] of [
      ['View grants', '/policy/grants'],
      ['View roles', '/policy/roles'],
      ['View scopes', '/policy/vocabulary'],
      ['View routes', '/policy/routes'],
    ] as const) {
      expect(screen.getByRole('link', { name })).toHaveAttribute('href', href);
    }
    // One line has room for the largest group; the tooltip names them all.
    expect(screen.getByText(/^\d agents, \d others$/)).toHaveAttribute(
      'title',
      expect.stringMatching(/agents, .*people, .*API key/),
    );
  });

  it('lists the newest grants by name, a trigger by the one it has', () => {
    render();
    const table = within(screen.getByRole('table'));
    for (const grant of RECENT_GRANTS) {
      expect(table.getAllByTitle(grant.principal_id)[0]).toBeInTheDocument();
    }
    expect(table.queryByText('PAT')).toBeNull();
    expect(table.queryByText('Human')).toBeNull();
  });

  it('shows the grants as rows on a narrow screen', () => {
    setViewportWidth(VIEWPORT.phone);
    render();
    expect(screen.queryByRole('table')).toBeNull();
    expect(screen.getByText('Recent grants')).toBeInTheDocument();
  });

  it('says so when there is no grant yet', () => {
    render({ recent: { ...RECENT, grants: [] } });
    expect(screen.getByRole('heading', { name: 'No grants yet' })).toBeInTheDocument();
  });

  it('says what did not load', () => {
    render({ recent: null });
    expect(screen.getByRole('alert')).toHaveTextContent('Grants did not load');
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(refresh).toHaveBeenCalled();
  });

  it('shows only the failure when the figures could not be read', () => {
    render({ stats: null });
    expect(screen.getByRole('alert')).toHaveTextContent('Policy did not load');
    expect(screen.queryByLabelText('Policy figures')).toBeNull();
  });
});
