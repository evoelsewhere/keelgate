/** @tier 3 — catalogs-scoped. The Plugins tab of the Catalogs page in each of its states. */

import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { PHONE, TABLET } from '@keelgate/components/story-viewports';
import { PreferencesProvider } from '../../_preferences/preferences-context';
import { PREFERENCE_DEFAULTS } from '../../_preferences/preferences.schema';
import { BUNDLE_FIXTURES, bundlesPage } from './bundle-story-fixtures';
import { PLUGIN_SUMMARIES } from './plugin-story-fixtures';
import { SkillsShell } from './skills-shell';
import { storyOverview } from './skills-story-fixtures';
import { SOURCE_LIST } from './source-story-fixtures';

const meta: Meta<typeof SkillsShell> = {
  title: 'Pages/Catalogs/Plugins',
  component: SkillsShell,
  parameters: {
    layout: 'fullscreen',
    nextjs: {
      appDirectory: true,
      navigation: { pathname: '/catalogs', query: { tab: 'plugins' } },
    },
  },
  decorators: [
    (Story) => (
      <PreferencesProvider initialPreferences={PREFERENCE_DEFAULTS}>
        <Story />
      </PreferencesProvider>
    ),
    (Story, context) =>
      bundlesPage({
        'GET /api/skills/plugins': () => {
          const mode = context.parameters.plugins as string | undefined;
          if (mode === 'loading') return new Promise<never>(() => {});
          if (mode === 'error') return new Response(null, { status: 500 });
          if (mode === 'empty') return { data: [] };
          if (mode === 'long') {
            const long = 'A very long name of a plugin that reviews every change of every team';
            return {
              data: PLUGIN_SUMMARIES.map((p) => ({
                ...p,
                title: `${long}, ${p.title}`,
                description: `${p.description} ${p.description} ${p.description}`,
                bundles: [
                  { slug: 'a', name: 'Code review for the platform team' },
                  { slug: 'b', name: 'Release engineering' },
                ],
              })),
            };
          }
          return { data: PLUGIN_SUMMARIES };
        },
        'GET /api/skills/sources': { data: SOURCE_LIST },
      })(Story, context),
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

export const List: Story = {};
export const Cards: Story = {
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByRole('button', { name: 'Card view' }));
  },
};
export const Loading: Story = { parameters: { plugins: 'loading' } };
export const DidNotLoad: Story = { parameters: { plugins: 'error' } };
export const Empty: Story = { parameters: { plugins: 'empty' } };
export const LongContent: Story = { parameters: { plugins: 'long' } };
export const NoMatches: Story = {
  play: async ({ canvasElement }) => {
    const search = await within(canvasElement).findByRole('textbox', { name: 'Search plugins' });
    await userEvent.type(search, 'nothing-matches');
  },
};
export const ReadOnly: Story = { parameters: { readOnly: true } };
export const Phone: Story = { ...PHONE };
export const Tablet: Story = { ...TABLET };
