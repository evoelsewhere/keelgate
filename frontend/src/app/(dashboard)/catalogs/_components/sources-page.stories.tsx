/** @tier 3 — catalogs-scoped. The list of sources in each of its states. */

import type { Meta, StoryObj } from '@storybook/react';
import { PHONE } from '@keelgate/components/story-viewports';
import { bundlesPage } from './bundle-story-fixtures';
import { SOURCE_LIST } from './source-story-fixtures';
import { SourcesPage } from './sources-page';

const PAGE = { nextjs: { appDirectory: true, navigation: { pathname: '/catalogs/sources' } } };

const meta: Meta<typeof SourcesPage> = {
  title: 'Pages/Skills and plugins/Sources',
  component: SourcesPage,
  parameters: { layout: 'fullscreen', ...PAGE },
  decorators: [bundlesPage({})],
  args: { sources: SOURCE_LIST, error: null },
};
export default meta;
type Story = StoryObj<typeof SourcesPage>;

export const List: Story = {};
export const ReadOnly: Story = { parameters: { ...PAGE, readOnly: true } };
export const Empty: Story = { args: { sources: [] } };
export const DidNotLoad: Story = {
  args: { sources: [], error: { status: 500, message: 'Could not load the sources. Try again.' } },
};
export const Phone: Story = { ...PHONE, parameters: { ...PAGE, ...PHONE.parameters } };
