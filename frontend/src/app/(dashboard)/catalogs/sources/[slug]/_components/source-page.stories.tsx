/** @tier 3 — skills/sources-scoped. A source's page. */

import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { bundlesPage, BUNDLE_FIXTURES } from '../../../_components/bundle-story-fixtures';
import {
  sourceDetail,
  sourceSummary,
  uploadsDetail,
} from '../../../_components/source-story-fixtures';
import { CLAUDE_PLUGIN } from '../../../_components/plugin-story-fixtures';
import { SourcePage } from './source-page';

const meta: Meta<typeof SourcePage> = {
  title: 'Pages/Skills and plugins/Source',
  component: SourcePage,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/catalogs/sources/acme-tools' } },
  },
  decorators: [bundlesPage({ 'GET /api/skills/bundles': { data: BUNDLE_FIXTURES } })],
  args: {
    initialSource: sourceDetail({ updateAvailable: true }),
    initialError: null,
  },
};
export default meta;
type Story = StoryObj<typeof SourcePage>;

export const UpdateAvailable: Story = {};

const PLUGINS = [
  {
    name: 'code-review',
    title: 'Code Review',
    description: '',
    plugin: true,
    whole: true,
    version: '1.2.0',
    counts: CLAUDE_PLUGIN.counts,
    programs: CLAUDE_PLUGIN.programs,
    commit: 'a',
    latestCommit: 'b',
    leftOut: [],
  },
  { name: 'docs', description: '', plugin: true, whole: false, leftOut: [] },
];

export const WithPlugins: Story = {
  args: { initialSource: sourceDetail({ plugins: PLUGINS, updateAvailable: true }) },
};

export const UploadedPlugins: Story = {
  args: { initialSource: { ...uploadsDetail(), plugins: PLUGINS.slice(0, 1) } },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByRole('button', { name: 'Remove Code Review' }));
  },
};

export const UpToDate: Story = {
  args: { initialSource: sourceDetail({ checkError: 'GitHub did not answer.' }) },
};

export const Uploads: Story = { args: { initialSource: uploadsDetail() } };

export const RemoveHeld: Story = {
  args: { initialSource: uploadsDetail() },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByRole('button', { name: 'Remove Triage' }));
  },
};

export const Declared: Story = {
  args: {
    initialSource: {
      ...sourceSummary({ name: 'company-skills', declared: true, skillCount: null }),
      plugins: [],
      skills: [],
      bundles: [],
    },
  },
};

export const ReadOnly: Story = { parameters: { readOnly: true } };
