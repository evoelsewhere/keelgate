/** @tier 3 — catalogs-scoped. The library and the bundles in each of their states, fetching through the mocked BFF. */

import type { Meta, StoryObj } from '@storybook/react';
import { expect, userEvent, within } from 'storybook/test';
import type { MockRequest } from '@keelgate/storybook/mock-api';
import { PHONE, TABLET } from '@keelgate/components/story-viewports';
import { PreferencesProvider } from '../../_preferences/preferences-context';
import { PREFERENCE_DEFAULTS } from '../../_preferences/preferences.schema';
import { BUNDLE_FIXTURES, bundlesPage } from './bundle-story-fixtures';
import { EMPTY_LIBRARY, WHOLE_LIBRARY, browseQuery, type LibraryBrowse } from '../_types';
import CatalogsLoading from '../loading';
import { CatalogsShell } from './catalogs-shell';
import {
  LIBRARY_BUNDLES,
  LIBRARY_SOURCES,
  answerLibraryRequest,
  storyLibrary,
} from './library-story-fixtures';
import { PLUGIN_SUMMARIES } from './plugin-story-fixtures';
import { MARKETPLACE_FIXTURES, STORY_FAVOURITES, answerSkills } from './skills-story-fixtures';

const UNAVAILABLE = 'This Marketplace could not be loaded. Try again later.';

/** The address of the library with these filters, which the page compares with what it was given. */
const at = (browse: Partial<LibraryBrowse> = {}) => ({
  nextjs: {
    appDirectory: true,
    navigation: {
      pathname: '/catalogs',
      query: Object.fromEntries(
        new URLSearchParams(browseQuery({ ...WHOLE_LIBRARY, ...browse }).slice(1)),
      ),
    },
  },
});

const meta: Meta<typeof CatalogsShell> = {
  title: 'Pages/Skills and plugins/Library and bundles',
  component: CatalogsShell,
  parameters: { layout: 'fullscreen', ...at() },
  decorators: [
    // The user's favourites, as the preferences document would return them.
    (Story) => (
      <PreferencesProvider
        initialPreferences={{
          ...PREFERENCE_DEFAULTS,
          skills: { favouriteSkills: STORY_FAVOURITES },
        }}
      >
        <Story />
      </PreferencesProvider>
    ),
    bundlesPage({
      // The BFF reads the stored favourites; the story stores these.
      'GET /api/skills/library': ({ url }: MockRequest) => ({
        data: answerLibraryRequest(url.searchParams, { favourites: STORY_FAVOURITES }),
      }),
      'GET /api/skills': ({ url }: MockRequest) => ({ data: answerSkills(url.searchParams) }),
      'GET /api/skills/plugins': { data: PLUGIN_SUMMARIES },
      'PUT /api/preferences': {},
    }),
  ],
  args: {
    library: storyLibrary(),
    sources: LIBRARY_SOURCES,
    sourcesError: null,
    marketplaces: MARKETPLACE_FIXTURES,
    initialBundles: LIBRARY_BUNDLES,
    initialBundlesError: null,
  },
};
export default meta;
type Story = StoryObj<typeof CatalogsShell>;

/** The story at an address with these filters. */
const filtered = (browse: Partial<LibraryBrowse>, favourites?: string[]): Story => ({
  parameters: at(browse),
  args: { library: storyLibrary(browse, favourites && { favourites }) },
});

export const Library: Story = {};

/** The sources with their numbers, the one that moved, and the way to all of them. */
export const SourceFilter: Story = {
  play: async ({ canvasElement }) => {
    await userEvent.click(
      await within(canvasElement).findByRole('button', { name: /^Filter by source/ }),
    );
  },
};

export const Filtered: Story = filtered({ source: 'official', kind: 'plugin', show: 'used' });
export const NotUsed: Story = filtered({ show: 'unused' });
export const Favourites: Story = filtered({ show: 'favourites' }, STORY_FAVOURITES);
export const NoFavourites: Story = filtered({ show: 'favourites' });
export const NothingMatches: Story = filtered({ search: 'nothing-matches' });
export const SourceNotFound: Story = filtered({ source: 'gone' });

/** An install with no source: one step, for a person who may take it and for one who may not. */
export const Empty: Story = {
  args: {
    library: { browse: WHOLE_LIBRARY, page: { ...EMPTY_LIBRARY, usageKnown: true }, error: null },
    sources: [],
    marketplaces: [],
    initialBundles: [],
  },
};
export const EmptyReadOnly: Story = { ...Empty, parameters: { ...at(), readOnly: true } };

/** Without skills:write: no Add. */
export const ReadOnly: Story = { parameters: { ...at(), readOnly: true } };

/** One source and every plugin did not load; the other skills still show. */
export const PartsDidNotLoad: Story = {
  args: {
    library: storyLibrary(
      {},
      {
        failures: [
          { kind: 'skill', source: 'mattpocock-skills', message: UNAVAILABLE },
          { kind: 'plugin', message: 'Could not load the plugins. Try again.' },
        ],
      },
    ),
  },
};

/** The agents cannot be read, so each row says its bundles only. */
export const UseUnknown: Story = {
  args: {
    library: storyLibrary({}, { bundles: LIBRARY_BUNDLES.map((b) => ({ ...b, agents: null })) }),
  },
};

export const DidNotLoad: Story = {
  args: {
    library: {
      browse: WHOLE_LIBRARY,
      page: EMPTY_LIBRARY,
      error: { status: 500, message: 'Could not load the skills. Try again.' },
    },
  },
};

/** The route's stand-in while the server loads the library's first page. */
export const Loading: Story = { render: () => <CatalogsLoading /> };

export const Phone: Story = { ...PHONE, parameters: { ...at(), ...PHONE.parameters } };
export const Tablet: Story = { ...TABLET, parameters: { ...at(), ...TABLET.parameters } };

/** The page at `/catalogs?tab=bundles`. */
const BUNDLES_TAB = {
  nextjs: { appDirectory: true, navigation: { pathname: '/catalogs', query: { tab: 'bundles' } } },
};

/** Office documents is declared in git: its row carries the managed-in-git badge. */
export const Bundles: Story = {
  parameters: BUNDLES_TAB,
  args: { initialBundles: BUNDLE_FIXTURES },
  play: async ({ canvasElement }) => {
    await expect(await within(canvasElement).findByText('Managed in git')).toBeVisible();
  },
};

export const BundlesEmpty: Story = { parameters: BUNDLES_TAB, args: { initialBundles: [] } };

/** Nothing to put in a bundle either: the step is in the library. */
export const BundlesOfEmptyInstall: Story = { ...Empty, parameters: BUNDLES_TAB };

/** Without skills:bundles:write: no New bundle. */
export const BundlesReadOnly: Story = { parameters: { ...BUNDLES_TAB, readOnly: true } };

export const BundlesUnavailable: Story = {
  parameters: BUNDLES_TAB,
  args: {
    initialBundles: [],
    initialBundlesError: { status: 500, message: 'Could not load the bundles. Try again.' },
  },
};

const openWizard: Story['play'] = async ({ canvasElement }) => {
  const body = within(canvasElement.ownerDocument.body);
  await userEvent.click(await body.findByRole('button', { name: 'New bundle' }));
  await userEvent.type(await body.findByPlaceholderText('Report writing'), 'Report writing');
};

/** The slug follows the name until it is edited. */
export const NewBundleDetails: Story = { parameters: BUNDLES_TAB, play: openWizard };

/** The chosen skills sit above the others, which leave them out. */
export const NewBundleSkills: Story = {
  parameters: BUNDLES_TAB,
  play: async (ctx) => {
    await openWizard!(ctx);
    const body = within(ctx.canvasElement.ownerDocument.body);
    await userEvent.click(body.getByRole('button', { name: /Continue/ }));
    await userEvent.type(await body.findByPlaceholderText('Search skills and plugins'), 'document');
    await userEvent.click(await body.findByRole('checkbox', { name: 'PDF Processing Guide' }));
    await userEvent.click(await body.findByRole('checkbox', { name: /^DOCX/ }));
  },
};

export const NewBundleReview: Story = {
  parameters: BUNDLES_TAB,
  play: async (ctx) => {
    await NewBundleSkills.play!(ctx);
    const body = within(ctx.canvasElement.ownerDocument.body);
    await userEvent.click(body.getByRole('button', { name: /Continue/ }));
  },
};

/** The Bundles page at a phone width. */
export const BundlesPhone: Story = {
  ...Bundles,
  ...PHONE,
  parameters: { ...Bundles.parameters, ...PHONE.parameters },
};

/** The Bundles page at a tablet width. */
export const BundlesTablet: Story = {
  ...Bundles,
  ...TABLET,
  parameters: { ...Bundles.parameters, ...TABLET.parameters },
};
