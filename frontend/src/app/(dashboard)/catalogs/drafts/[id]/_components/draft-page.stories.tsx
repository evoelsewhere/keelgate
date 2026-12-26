/** @tier 3 — skills/drafts-scoped. The preview of an import, an upload and an update. */

import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import type { MockRequest } from '@keelgate/storybook/mock-api';
import { bundlesPage } from '../../../_components/bundle-story-fixtures';
import {
  DOCS_READ,
  draftPlugin,
  draftSkill,
  marketplaceDraft,
  UPDATE_PLUGIN,
  updateDraft,
  uploadDraft,
} from '../../../_components/source-story-fixtures';
import {
  CLAUDE_PLUGIN,
  DRAFT_PLUGIN,
  pluginDraft,
  pluginFile,
  pluginUpdateDraft,
  UPDATED_PLUGIN,
} from '../../../_components/plugin-story-fixtures';
import { DraftPage } from './draft-page';

const DRAFTS = {
  'draft-1': marketplaceDraft,
  'draft-update': updateDraft,
  'draft-upload': uploadDraft,
  'draft-plugin': pluginDraft,
  'draft-plugin-update': pluginUpdateDraft,
};

const FILE_TEXT = `#!/usr/bin/env python3
"""Fill the fields of a PDF form from a JSON file, and save the result beside the original."""

import json
import sys

# <img src="https://example.com/pixel.png"> stays text, as does **this**.
with open(sys.argv[2]) as values:
    print(json.dumps(json.load(values), indent=2))
`;

const meta: Meta<typeof DraftPage> = {
  title: 'Pages/Skills and plugins/Preview',
  component: DraftPage,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/catalogs/drafts/draft-1' } },
  },
  decorators: [
    bundlesPage({
      'GET /api/skills/drafts/:id': ({ url }: MockRequest) => {
        const draft = DRAFTS[url.pathname.split('/').pop() as keyof typeof DRAFTS];
        return draft
          ? { data: draft() }
          : new Response(JSON.stringify({ code: 'not_found', message: 'Preview not found.' }), {
              status: 404,
            });
      },
      'GET /api/skills/drafts/:id/plugins/:name/file': ({ url }: MockRequest) => ({
        data: url.pathname.includes('draft-plugin')
          ? pluginFile(url.searchParams.get('file')!)
          : { path: url.searchParams.get('file'), content: FILE_TEXT },
      }),
      'GET /api/skills/plugins/:source/:name': { data: CLAUDE_PLUGIN },
      'GET /api/skills/drafts/:id/plugins/:name': ({ url }: MockRequest) => {
        const name = url.pathname.split('/').pop()!;
        if (url.pathname.includes('draft-plugin-update')) return { data: UPDATED_PLUGIN };
        if (name === 'code-review' && url.pathname.includes('draft-plugin'))
          return { data: DRAFT_PLUGIN };
        if (url.pathname.includes('draft-update')) return { data: UPDATE_PLUGIN };
        if (url.pathname.includes('draft-upload')) return { data: uploadDraft().plugins[0] };
        if (name === 'docs') return { data: DOCS_READ };
        return {
          data: draftPlugin({
            name,
            read: true,
            skills: [draftSkill({ path: `plugins/${name}/skills/${name}`, name, title: name })],
          }),
        };
      },
    }),
  ],
  args: { id: 'draft-1', origin: { address: 'acme/market' } },
};
export default meta;
type Story = StoryObj<typeof DraftPage>;

export const Marketplace: Story = {};

const openAndChoose: Story['play'] = async ({ canvasElement }) => {
  const canvas = within(canvasElement);
  await userEvent.click(await canvas.findByRole('button', { name: 'Show docs' }));
  await userEvent.click(canvas.getByRole('checkbox', { name: 'Import docs' }));
  await canvas.findByText('1 plugin, 2 skills chosen');
};

/** A plugin opened and taken whole. */
export const Chosen: Story = { play: openAndChoose };

export const ImportOptions: Story = {
  play: async (ctx) => {
    await openAndChoose!(ctx);
    const body = within(ctx.canvasElement.ownerDocument.body);
    await userEvent.click(await body.findByRole('button', { name: 'Import' }));
  },
};

/** A file of a skill, read before the import. */
export const ReadFile: Story = {
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByRole('button', { name: 'Show docs' }));
    await userEvent.click(await canvas.findByRole('button', { name: 'Files of PDF' }));
    await userEvent.click(canvas.getByRole('button', { name: /scripts\/fill\.py/ }));
    await canvas.findByRole('figure');
  },
};

export const Update: Story = { args: { id: 'draft-update', origin: { source: 'acme-tools' } } };

export const Upload: Story = { args: { id: 'draft-upload', origin: { upload: true } } };

const openPlugin: Story['play'] = async ({ canvasElement }) => {
  const canvas = within(canvasElement);
  await userEvent.click(await canvas.findByRole('button', { name: 'Show Code Review' }));
  await userEvent.click(canvas.getByRole('checkbox', { name: 'Import Code Review' }));
};

/** A plugin with every kind of part, laid out as its page will be. */
export const WholePlugin: Story = {
  args: { id: 'draft-plugin' },
  play: openPlugin,
};

/** The scripts of a hook are shown, then it can be accepted with the import. */
export const AcceptNow: Story = {
  args: { id: 'draft-plugin' },
  play: async (ctx) => {
    await openPlugin!(ctx);
    const canvas = within(ctx.canvasElement);
    const hook = within(await canvas.findByRole('group', { name: 'PreToolUse-1' }));
    await userEvent.click(hook.getByRole('button', { name: /^Show / }));
    await userEvent.click(await hook.findByRole('checkbox', { name: 'Accept PreToolUse-1 now' }));
    hook.getByRole('checkbox', { name: 'Accept PreToolUse-1 now' }).scrollIntoView();
  },
};

export const WholePluginReadOnly: Story = {
  ...WholePlugin,
  parameters: { readOnly: true },
};

/** An update of an imported plugin: what stops running, what moves and what changed. */
export const PluginUpdate: Story = {
  args: { id: 'draft-plugin-update', origin: { source: 'official' } },
};

export const Expired: Story = { args: { id: 'gone' } };
