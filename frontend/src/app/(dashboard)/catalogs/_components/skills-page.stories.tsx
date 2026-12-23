/** @tier 3 — skills-scoped. The Skills overview in each of its states, fetching later pages through the mocked BFF. */

import type { Meta, StoryObj } from '@storybook/react';
import { expect, userEvent, within } from 'storybook/test';
import type { MockRequest } from '@keelgate/storybook/mock-api';
import { BUNDLE_FIXTURES, bundlesPage } from './bundle-story-fixtures';
import { PreferencesProvider } from '../../_preferences/preferences-context';
import { PREFERENCE_DEFAULTS } from '../../_preferences/preferences.schema';
import { toBrowse } from '../_types';
import SkillsLoading from '../loading';
import { SkillsShell } from './skills-shell';
import { skillsPage, STORY_FAVOURITES, storyOverview } from './skills-story-fixtures';
import { SOURCE_LIST } from './source-story-fixtures';
import { PHONE, TABLET } from '@keelgate/components/story-viewports';

const UNAVAILABLE = 'This Marketplace could not be loaded. Try again later.';

const meta: Meta<typeof SkillsShell> = {
  title: 'Pages/Catalogs/Overview',
  component: SkillsShell,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/catalogs' } },
  },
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
      'GET /api/skills': ({ url }: MockRequest) => {
        const query = Object.fromEntries(url.searchParams);
        // The BFF reads the stored favourites; the story stores these.
        return { data: skillsPage(toBrowse(query), STORY_FAVOURITES) };
      },
      'PUT /api/preferences': {},
      'GET /api/skills/sources': { data: SOURCE_LIST },
    }),
  ],
  args: {
    initialOverview: storyOverview(),
    initialError: null,
    initialBundles: BUNDLE_FIXTURES,
    initialBundlesError: null,
  },
};
export default meta;
type Story = StoryObj<typeof SkillsShell>;

/** The page at `/catalogs?tab=bundles`, which opens the Bundles tab. */
const BUNDLES_TAB = {
  nextjs: { appDirectory: true, navigation: { pathname: '/catalogs', query: { tab: 'bundles' } } },
};

export const AllMarketplaces: Story = {};

/** Office documents is declared in git: its row carries the managed-in-git badge. */
export const Bundles: Story = {
  parameters: BUNDLES_TAB,
  play: async ({ canvasElement }) => {
    await expect(await within(canvasElement).findByText('Managed in git')).toBeVisible();
  },
};

export const BundlesEmpty: Story = { parameters: BUNDLES_TAB, args: { initialBundles: [] } };

/** Without skills:bundles:write: no New bundle. */
export const BundlesReadOnly: Story = { parameters: { ...BUNDLES_TAB, readOnly: true } };

export const Sources: Story = {
  parameters: {
    nextjs: {
      appDirectory: true,
      navigation: { pathname: '/catalogs', query: { tab: 'sources' } },
    },
  },
};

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

/** The chosen skills sit above the catalog, which leaves them out. */
export const NewBundleSkills: Story = {
  parameters: BUNDLES_TAB,
  play: async (ctx) => {
    await openWizard!(ctx);
    const body = within(ctx.canvasElement.ownerDocument.body);
    await userEvent.click(body.getByRole('button', { name: /Continue/ }));
    await userEvent.type(await body.findByPlaceholderText('Search skills'), 'document');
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

export const OneMarketplace: Story = {
  args: { initialOverview: storyOverview({ marketplace: 'anthropic-skills' }) },
};

/** The second view: smaller cards, each a link to its skill. */
export const CardView: Story = {
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByRole('button', { name: 'Card view' }));
  },
};

/** The route's stand-in while the server loads the Marketplaces and the first page. */
export const Loading: Story = { render: () => <SkillsLoading /> };

export const Favourites: Story = {
  args: { initialOverview: storyOverview({ favourites: true }, STORY_FAVOURITES) },
};

export const NoSearchMatches: Story = {
  args: { initialOverview: storyOverview({ search: 'nothing-matches' }) },
};

export const SomeMarketplacesUnavailable: Story = {
  args: {
    initialOverview: {
      ...storyOverview(),
      failures: [{ marketplace: 'mattpocock-skills', message: UNAVAILABLE }],
    },
  },
};

export const UnavailableMarketplace: Story = {
  args: {
    initialOverview: {
      ...storyOverview({ marketplace: 'anthropic-skills' }),
      skills: [],
      total: 0,
    },
    initialError: { status: 502, message: UNAVAILABLE },
  },
};

export const NoMarketplaces: Story = {
  args: { initialOverview: { ...storyOverview(), marketplaces: [], skills: [], total: 0 } },
};

/** The skills catalog at a phone width. */
export const AllMarketplacesPhone: Story = {
  ...AllMarketplaces,
  ...PHONE,
  parameters: { ...AllMarketplaces.parameters, ...PHONE.parameters },
};

/** The skills catalog at a tablet width. */
export const AllMarketplacesTablet: Story = {
  ...AllMarketplaces,
  ...TABLET,
  parameters: { ...AllMarketplaces.parameters, ...TABLET.parameters },
};

/** The Bundles tab at a phone width. */
export const BundlesPhone: Story = {
  ...Bundles,
  ...PHONE,
  parameters: { ...Bundles.parameters, ...PHONE.parameters },
};

/** The Bundles tab at a tablet width. */
export const BundlesTablet: Story = {
  ...Bundles,
  ...TABLET,
  parameters: { ...Bundles.parameters, ...TABLET.parameters },
};
