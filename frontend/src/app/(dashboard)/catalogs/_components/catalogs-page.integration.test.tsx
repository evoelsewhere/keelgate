/** Integration tests for the library and the Bundles page, rendered through CatalogsShell with MSW. */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { recordCard } from '@keelgate/test-utils/record-card';
import { http, HttpResponse } from 'msw';
import { ALL_TEST_SCOPES, renderWithProviders, server } from '@keelgate/test-utils';
import {
  BUNDLES_WRITE_SCOPE,
  EMPTY_LIBRARY,
  SKILLS_WRITE_SCOPE,
  WHOLE_LIBRARY,
  browseQuery,
} from '../_types';
import { BUNDLE_FIXTURES } from './bundle-story-fixtures';
import { CatalogsShell, type CatalogsShellProps } from './catalogs-shell';
import {
  LIBRARY_BUNDLES,
  LIBRARY_SOURCES,
  answerLibraryRequest,
  storyLibrary,
} from './library-story-fixtures';
import { MARKETPLACE_FIXTURES } from './skills-story-fixtures';

const push = vi.fn();
// The page reads its tab from the address, as Next's useSearchParams would after replaceState.
vi.mock('next/navigation', () => ({
  useRouter: () => ({ push, refresh: vi.fn() }),
  useSearchParams: () => new URLSearchParams(window.location.search),
}));

const WRITER = [...ALL_TEST_SCOPES, BUNDLES_WRITE_SCOPE, SKILLS_WRITE_SCOPE];
const EMPTY_INSTALL: Partial<CatalogsShellProps> = {
  library: { browse: WHOLE_LIBRARY, page: { ...EMPTY_LIBRARY, usageKnown: true }, error: null },
  sources: [],
  marketplaces: [],
  initialBundles: [],
};

function renderShell(props: Partial<CatalogsShellProps> = {}, scopes = ALL_TEST_SCOPES) {
  return renderWithProviders(
    <CatalogsShell
      library={storyLibrary()}
      sources={LIBRARY_SOURCES}
      sourcesError={null}
      marketplaces={MARKETPLACE_FIXTURES}
      initialBundles={LIBRARY_BUNDLES}
      initialBundlesError={null}
      {...props}
    />,
    { scopes },
  );
}

/** The address matches the filters, as after a server render, so nothing is restored. */
function renderLibrary(library = storyLibrary(), scopes?: string[]) {
  window.history.replaceState(null, '', `/catalogs${browseQuery(library.browse)}`);
  return renderShell({ library }, scopes);
}

function renderBundles(scopes: string[], props: Partial<CatalogsShellProps> = {}) {
  window.history.replaceState(null, '', '/catalogs?tab=bundles');
  return renderShell({ initialBundles: BUNDLE_FIXTURES, ...props }, scopes);
}

function desktop() {
  vi.spyOn(window, 'matchMedia').mockReturnValue({
    matches: true,
    addEventListener: () => {},
    removeEventListener: () => {},
  } as unknown as MediaQueryList);
}

let asked: string[];
beforeEach(() => {
  push.mockReset();
  asked = [];
  window.history.replaceState(null, '', '/catalogs');
  server.use(
    http.get('/api/skills/library', ({ request }) => {
      const { search, searchParams } = new URL(request.url);
      asked.push(search);
      return HttpResponse.json({ data: answerLibraryRequest(searchParams) });
    }),
  );
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const openMenu = (name: RegExp) => userEvent.click(screen.getByRole('button', { name }));
const choice = (name: RegExp) => screen.getByRole('menuitemradio', { name });

describe('the library', () => {
  it('lists skills and plugins in one table, with their type, source and agents', async () => {
    desktop();
    renderLibrary(storyLibrary({ search: 'review' }));

    expect(screen.getByRole('heading', { name: 'Library' })).toBeVisible();
    const plugin = screen.getByRole('row', { name: 'Open Code Review' });
    expect(within(plugin).getByText('Plugin')).toBeVisible();
    expect(within(plugin).getByText('anthropics/claude-plugins-official')).toBeVisible();
    expect(within(plugin).getByText('Code Reviewer, Release Bot')).toBeVisible();
    expect(within(plugin).getByText('In Code review kit')).toBeVisible();
    expect(within(plugin).getByText('2 programs to accept')).toBeVisible();
    const skill = screen.getByRole('row', { name: 'Open Code review' });
    expect(within(skill).getByText('Skill')).toBeVisible();
    expect(within(skill).getByText('mattpocock/skills')).toBeVisible();
    expect(within(skill).getByText('Internal')).toBeVisible();

    await userEvent.click(plugin);
    expect(push).toHaveBeenCalledWith('/catalogs/plugins/official/code-review?search=review');
  });

  it('says how many more agents have it, and when none has', () => {
    desktop();
    const { unmount } = renderLibrary(storyLibrary({ search: 'pdf' }));
    const row = within(screen.getByRole('row', { name: 'Open PDF Processing Guide' }));
    expect(row.getByText('+1')).toBeVisible();
    unmount();

    renderLibrary(storyLibrary({ search: 'academy' }));
    expect(screen.getByText('No agent yet')).toBeVisible();
  });

  it('counts each type and filters by it on the first page', async () => {
    renderLibrary(storyLibrary({ page: 2 }));

    expect(screen.getByRole('button', { name: /^All\s*25$/ })).toBeVisible();
    expect(screen.getByRole('button', { name: /^Skills\s*20$/ })).toBeVisible();
    await userEvent.click(screen.getByRole('button', { name: /^Plugins\s*5$/ }));

    expect(window.location.search).toBe('?type=plugins');
    expect(await screen.findByText('5 plugins')).toBeVisible();
    expect(asked).toEqual(['?type=plugins']);
  });

  it('filters by a source, says which has a newer version, and leads to all of them', async () => {
    renderLibrary();

    await openMenu(/^Filter by source, Source: all/);
    expect(choice(/^All sources/)).toBeChecked();
    expect(choice(/^anthropics\/claude-plugins-official/)).toHaveTextContent('Update available3');
    expect(choice(/^Uploads/)).toHaveTextContent('0');
    expect(screen.getByRole('menuitem', { name: 'Manage sources' })).toHaveAttribute(
      'href',
      '/catalogs/sources',
    );
    await userEvent.click(choice(/^obra\/superpowers/));

    expect(window.location.search).toBe('?source=partner-skills');
    expect(await screen.findByRole('button', { name: /Source: obra\/superpowers/ })).toBeVisible();
    expect(await screen.findByText('4 skills')).toBeVisible();
  });

  it('filters by use with the keyboard', async () => {
    renderLibrary();

    screen.getByRole('button', { name: /^Filter by use/ }).focus();
    await userEvent.keyboard('{Enter}');
    expect(screen.getAllByRole('menuitemradio').map((item) => item.textContent)).toEqual([
      'Any',
      'Used by an agent',
      'Used by no agent',
      'Your favourites',
    ]);
    await userEvent.keyboard('{ArrowDown}{Enter}');

    await waitFor(() => expect(asked).toEqual(['?used=yes']));
    expect(screen.getByRole('button', { name: /^Filter by use/ })).toHaveTextContent(
      'Used by an agent',
    );
  });

  it('offers no filter by use while it is not known, and says the bundles only', async () => {
    const bundles = LIBRARY_BUNDLES.map((b) => ({ ...b, agents: null }));
    renderLibrary(storyLibrary({ search: 'academy' }, { bundles }));
    expect(screen.getByText('Unknown')).toBeVisible();

    await openMenu(/^Filter by use/);
    expect(screen.getAllByRole('menuitemradio')).toHaveLength(2);
  });

  it('asks for three characters, counted in code points, before it searches', async () => {
    renderLibrary();

    await userEvent.type(
      screen.getByRole('searchbox', { name: 'Search skills and plugins' }),
      '👍👍',
    );

    expect(screen.getByText('Type at least 3 characters to search.')).toBeVisible();
  });

  it('lists rows on a phone, and opens one with the way back', async () => {
    renderLibrary(storyLibrary({ search: 'ing' }));

    expect(screen.queryByRole('table')).not.toBeInTheDocument();
    const row = screen.getByRole('button', { name: 'Open PDF Processing Guide' });
    const { getByText } = within(recordCard('Open PDF Processing Guide'));
    expect(getByText('anthropics/skills')).toBeVisible();
    await userEvent.click(row);
    expect(push).toHaveBeenCalledWith('/catalogs/skills/anthropic-skills/skills/pdf?search=ing');
  });

  it('keeps the favourite and the menu of a row from opening it', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    vi.stubGlobal('navigator', Object.create(navigator, { clipboard: { value: { writeText } } }));
    renderLibrary(storyLibrary({ source: 'anthropic-skills', search: 'pdf' }));
    const row = within(recordCard('Open PDF Processing Guide'));

    await userEvent.click(row.getByRole('button', { name: /favourites/ }));
    await userEvent.click(
      row.getByRole('button', { name: 'More actions for PDF Processing Guide' }),
    );
    expect(screen.getByRole('menuitem', { name: 'Open its source' })).toHaveAttribute(
      'href',
      '/catalogs/sources/anthropic-skills',
    );
    await userEvent.click(screen.getByRole('menuitem', { name: 'Copy link' }));

    expect(await screen.findByText('Link copied')).toBeVisible();
    expect(writeText).toHaveBeenCalledWith(
      `${window.location.origin}/catalogs/skills/anthropic-skills/skills/pdf`,
    );
    expect(push).not.toHaveBeenCalled();
  });

  it('names a source and a kind that did not load, and shows the rest', () => {
    renderLibrary(
      storyLibrary(
        {},
        {
          failures: [
            {
              kind: 'skill',
              source: 'mattpocock-skills',
              message: 'This Marketplace could not be loaded.',
            },
            { kind: 'plugin', message: 'Could not load the plugins. Try again.' },
          ],
        },
      ),
    );

    expect(screen.getByText('mattpocock/skills did not load')).toBeVisible();
    // The gateway's reason says no more than the heading, so only the consequence is left.
    expect(screen.getByText('Its skills are missing from this list.')).toBeVisible();
    expect(screen.getByText('Plugins did not load')).toBeVisible();
    expect(screen.getByRole('button', { name: 'Open Algorithmic art' })).toBeVisible();
  });

  it('shows the list when the sources did not load, and says so', () => {
    renderShell({ sources: [], sourcesError: { status: 500, message: 'Could not load them.' } });

    expect(screen.getByText('Sources did not load')).toBeVisible();
    expect(screen.getByRole('button', { name: 'Open Algorithmic art' })).toBeVisible();
  });

  it('says why nothing shows, and clears the filters', async () => {
    const { unmount } = renderLibrary(storyLibrary({ show: 'favourites' }));
    expect(screen.getByText('No favourites')).toBeVisible();
    unmount();

    const gone = renderLibrary(storyLibrary({ source: 'gone' }));
    expect(screen.getByText('Source not found')).toBeVisible();
    gone.unmount();

    renderLibrary(storyLibrary({ search: 'nothing-matches' }));
    expect(screen.getByText('Nothing matches')).toBeVisible();
    await userEvent.click(screen.getByRole('button', { name: 'Clear filters' }));
    expect(await screen.findByRole('button', { name: 'Open Algorithmic art' })).toBeVisible();
    expect(window.location.search).toBe('');
  });

  it('offers a retry in place of the list when it did not load', () => {
    renderLibrary({
      ...storyLibrary(),
      page: EMPTY_LIBRARY,
      error: { status: 500, message: 'No.' },
    });

    expect(screen.getByRole('button', { name: 'Try again' })).toBeVisible();
    expect(screen.queryByText('Nothing in the library')).not.toBeInTheDocument();
  });
});

describe('an empty install', () => {
  it('has one step in the library, and none for a person who may not take it', () => {
    const { unmount } = renderShell(EMPTY_INSTALL, WRITER);
    expect(screen.getByText('Add your first skill or plugin')).toBeVisible();
    expect(screen.getAllByRole('button').map((b) => b.textContent)).toEqual(['Add']);
    unmount();

    renderShell(EMPTY_INSTALL);
    expect(screen.queryByRole('button')).not.toBeInTheDocument();
    expect(screen.getByText(/^An admin adds them/)).toBeVisible();
  });

  it('leads from Bundles to the library, with nothing to make a bundle of', () => {
    renderBundles(WRITER, EMPTY_INSTALL);

    expect(screen.getByRole('link', { name: 'Go to the library' })).toHaveAttribute(
      'href',
      '/catalogs',
    );
    expect(screen.queryByRole('button', { name: 'New bundle' })).not.toBeInTheDocument();
  });
});

describe('Bundles', () => {
  it('says what a bundle is', () => {
    renderBundles(ALL_TEST_SCOPES);
    expect(screen.getByRole('heading', { name: 'Bundles' })).toBeVisible();
    expect(screen.getByText(/^A bundle is a set of skills and plugins/)).toBeVisible();
  });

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

  it('offers New bundle only with skills:bundles:write, and on this page only', () => {
    const { unmount } = renderBundles(ALL_TEST_SCOPES);
    expect(screen.queryByRole('button', { name: 'New bundle' })).not.toBeInTheDocument();
    unmount();

    const bundles = renderBundles(WRITER);
    expect(screen.getByRole('button', { name: 'New bundle' })).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Add' })).not.toBeInTheDocument();
    bundles.unmount();

    renderLibrary(storyLibrary(), WRITER);
    expect(screen.queryByRole('button', { name: 'New bundle' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Open Code review kit' })).not.toBeInTheDocument();
  });
});
