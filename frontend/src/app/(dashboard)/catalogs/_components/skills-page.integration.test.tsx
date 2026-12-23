/** Integration tests for the Skills overview states, rendered through SkillsShell with MSW. */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { ALL_TEST_SCOPES, renderWithProviders, server } from '@keelgate/test-utils';
import { SkillsShell } from './skills-shell';
import { BUNDLE_FIXTURES } from './bundle-story-fixtures';
import { PLUGIN_SUMMARIES } from './plugin-story-fixtures';
import { SOURCE_LIST } from './source-story-fixtures';
import { MARKETPLACE_FIXTURES, storyOverview } from './skills-story-fixtures';
import {
  BUNDLES_WRITE_SCOPE,
  browseQuery,
  type SkillsLoadError,
  type SkillsOverview,
} from '../_types';

const push = vi.fn();
// The page reads its tab from the address, as Next's useSearchParams would after replaceState.
vi.mock('next/navigation', () => ({
  useRouter: () => ({ push, refresh: vi.fn() }),
  useSearchParams: () => new URLSearchParams(window.location.search),
}));

/** The address matches the browse values, as after a server render, so nothing is restored. */
function renderPage(overview: SkillsOverview, error: SkillsLoadError | null = null) {
  window.history.replaceState(null, '', `/catalogs${browseQuery(overview.browse)}`);
  return renderWithProviders(
    <SkillsShell
      initialOverview={overview}
      initialError={error}
      initialBundles={BUNDLE_FIXTURES}
      initialBundlesError={null}
    />,
  );
}

function renderBundles(scopes: string[], bundles = BUNDLE_FIXTURES) {
  window.history.replaceState(null, '', '/catalogs?tab=bundles');
  return renderWithProviders(
    <SkillsShell
      initialOverview={storyOverview()}
      initialError={null}
      initialBundles={bundles}
      initialBundlesError={null}
    />,
    { scopes },
  );
}

beforeEach(() => {
  server.use(
    http.get('/api/skills/plugins', () => HttpResponse.json({ data: PLUGIN_SUMMARIES })),
    http.get('/api/skills/sources', () => HttpResponse.json({ data: SOURCE_LIST })),
  );
});

describe('Plugins tab', () => {
  const plugins = () => {
    window.history.replaceState(null, '', '/catalogs?tab=plugins');
    return renderWithProviders(
      <SkillsShell
        initialOverview={storyOverview()}
        initialError={null}
        initialBundles={BUNDLE_FIXTURES}
        initialBundlesError={null}
      />,
    );
  };

  it('says what each plugin holds and what of it waits, and counts them on the tab', async () => {
    plugins();

    expect(await screen.findByText('2 programs to accept')).toBeVisible();
    expect(screen.getByText('1 server changed')).toBeVisible();
    expect(screen.getByRole('tab', { name: /^Plugins ?5$/ })).toHaveAttribute(
      'aria-selected',
      'true',
    );
  });

  it('searches and filters by what a plugin holds, and clears both', async () => {
    plugins();
    await screen.findByRole('button', { name: 'Open Code Review' });

    await userEvent.selectOptions(screen.getByLabelText('Filter by what a plugin holds'), 'rule');
    expect(screen.queryByRole('button', { name: 'Open Figma' })).not.toBeInTheDocument();
    await userEvent.type(screen.getByLabelText('Search plugins'), 'nothing here');
    await userEvent.click(screen.getByRole('button', { name: 'Clear filters' }));

    expect(screen.getByRole('button', { name: 'Open Figma' })).toBeVisible();
  });
});

describe('Bundles tab', () => {
  it('lists each bundle with its skills and agent count, and opens one', async () => {
    renderBundles(ALL_TEST_SCOPES);

    const row = screen.getByRole('button', { name: 'Open Code review kit' });
    expect(
      screen.getByText(
        'How we review pull requests: read the change, find its callers, test before approving.',
      ),
    ).toBeVisible();
    await userEvent.click(row);
    expect(push).toHaveBeenCalledWith('/catalogs/bundles/code-review-kit');
  });

  it('marks a bundle declared in git, briefly: the repository is on its page', () => {
    renderBundles(ALL_TEST_SCOPES);

    expect(screen.getByText('Managed in git')).toBeVisible();
  });

  it('offers New bundle only with skills:bundles:write', () => {
    const { unmount } = renderBundles(ALL_TEST_SCOPES);
    expect(screen.queryByRole('button', { name: 'New bundle' })).not.toBeInTheDocument();
    unmount();

    renderBundles([...ALL_TEST_SCOPES, BUNDLES_WRITE_SCOPE]);
    expect(screen.getByRole('button', { name: 'New bundle' })).toBeVisible();
  });

  it('reads the tab from the address and writes it back', async () => {
    const { unmount } = renderBundles(ALL_TEST_SCOPES);
    expect(screen.getByRole('tab', { name: /^Bundles/ })).toHaveAttribute('aria-selected', 'true');
    expect(screen.getByRole('button', { name: 'Open Code review kit' })).toBeVisible();
    await userEvent.click(screen.getByRole('tab', { name: /^Skills/ }));
    expect(window.location.search).toBe('');
    unmount();

    renderPage(storyOverview());
    expect(screen.getByRole('tab', { name: /^Skills/ })).toHaveAttribute('aria-selected', 'true');
    await userEvent.click(screen.getByRole('tab', { name: /^Bundles/ }));
    expect(window.location.search).toBe('?tab=bundles');
  });
});

function desktop() {
  vi.spyOn(window, 'matchMedia').mockReturnValue({
    matches: true,
    addEventListener: () => {},
    removeEventListener: () => {},
  } as unknown as MediaQueryList);
}

beforeEach(() => {
  push.mockReset();
  window.history.replaceState(null, '', '/catalogs');
});
afterEach(() => vi.restoreAllMocks());

describe('SkillsPage', () => {
  it('shows a chip per Marketplace with its origin and count, and no count while it is unknown', () => {
    const unread = { ...MARKETPLACE_FIXTURES[2], skillCount: null };
    renderPage({
      ...storyOverview(),
      marketplaces: [MARKETPLACE_FIXTURES[0], MARKETPLACE_FIXTURES[1], unread],
    });

    expect(screen.getByRole('button', { name: /^anthropics\/skills\s*12$/ })).toBeVisible();
    expect(screen.getByRole('button', { name: /^mattpocock\/skills$/ })).toBeVisible();
    expect(screen.getByRole('button', { name: /^All$/ })).toBeVisible();
  });

  it('asks for three characters, counted in code points, before it searches', async () => {
    renderPage(storyOverview());

    await userEvent.type(screen.getByRole('textbox', { name: 'Search skills' }), '👍👍');

    expect(screen.getByText('Type at least 3 characters to search.')).toBeVisible();
  });

  it('lists rows on a phone, without a view toggle, and opens one with the way back', async () => {
    renderPage(storyOverview({ search: 'ing' }));

    expect(screen.queryByRole('button', { name: 'List view' })).not.toBeInTheDocument();
    expect(screen.getByText(/^1–\d+ of \d+$|^\d+ skills?$/)).toBeVisible();
    const row = screen.getByRole('button', { name: 'Open PDF Processing Guide' });
    expect(within(row).getByText('anthropics/skills')).toBeVisible();
    expect(within(row).queryByText('External')).not.toBeInTheDocument();
    await userEvent.click(row);
    expect(push).toHaveBeenCalledWith('/catalogs/skills/anthropic-skills/skills/pdf?search=ing');
  });

  it('keeps the favourite of a row from opening it', async () => {
    renderPage(storyOverview({ marketplace: 'anthropic-skills' }));
    const row = screen.getByRole('button', { name: 'Open PDF Processing Guide' });

    await userEvent.click(within(row).getByRole('button', { name: /favourites/ }));

    expect(push).not.toHaveBeenCalled();
  });

  it('lists skills with their source and bundles by default on a desktop, and opens one', async () => {
    desktop();
    renderPage(storyOverview({ search: 'ing' }));

    expect(screen.getByRole('columnheader', { name: 'Bundles' })).toBeInTheDocument();
    const row = screen.getByRole('row', { name: 'Open PDF Processing Guide' });
    expect(within(row).getByText('anthropics/skills')).toBeInTheDocument();
    expect(within(row).getByText('+1')).toBeInTheDocument();
    await userEvent.click(row);
    expect(push).toHaveBeenCalledWith('/catalogs/skills/anthropic-skills/skills/pdf?search=ing');
  });

  it('shows cards as the second view, each name a link to its skill', async () => {
    desktop();
    renderPage(storyOverview({ marketplace: 'anthropic-skills' }));

    await userEvent.click(screen.getByRole('button', { name: 'Card view' }));

    expect(screen.queryByRole('table')).not.toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'PDF Processing Guide' })).toHaveAttribute(
      'href',
      '/catalogs/skills/anthropic-skills/skills/pdf?marketplace=anthropic-skills',
    );
  });

  it('offers New bundle on the Catalog to a person who may create one', () => {
    window.history.replaceState(null, '', '/catalogs');
    renderWithProviders(
      <SkillsShell
        initialOverview={storyOverview()}
        initialError={null}
        initialBundles={BUNDLE_FIXTURES}
        initialBundlesError={null}
      />,
      { scopes: [...ALL_TEST_SCOPES, BUNDLES_WRITE_SCOPE] },
    );

    expect(screen.getByRole('button', { name: 'New bundle' })).toBeInTheDocument();
  });

  it('names a Marketplace the all-Marketplaces page left out', () => {
    renderPage({
      ...storyOverview(),
      failures: [
        { marketplace: 'mattpocock-skills', message: 'This Marketplace could not be loaded.' },
      ],
    });

    expect(screen.getByText('mattpocock/skills did not load')).toBeVisible();
    // The gateway's reason says no more than the heading, so only the consequence is left.
    expect(screen.getByText('Its skills are missing from this list.')).toBeVisible();
  });

  it('offers no view toggle in an error state', () => {
    desktop();
    renderPage(
      { ...storyOverview({ marketplace: 'anthropic-skills' }), skills: [], total: 0 },
      { status: 502, message: 'This Marketplace could not be loaded. Try again later.' },
    );

    expect(screen.getByRole('button', { name: 'Try again' })).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Card view' })).not.toBeInTheDocument();
  });

  it('says how to add a favourite when the Favourites view is empty', () => {
    renderPage(storyOverview({ favourites: true }));

    expect(screen.getByText('No favourite skills')).toBeVisible();
  });

  it('says so when the address names no known Marketplace', () => {
    renderPage(storyOverview({ marketplace: 'gone' }));

    expect(screen.getByText('Marketplace not found')).toBeVisible();
  });

  it('says so when the tenant has no Marketplaces', () => {
    renderPage({ ...storyOverview(), marketplaces: [], skills: [], total: 0 });

    expect(screen.getByText('No marketplaces yet')).toBeVisible();
  });
});
