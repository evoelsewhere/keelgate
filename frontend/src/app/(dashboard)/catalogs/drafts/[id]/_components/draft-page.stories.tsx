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
import { DraftPage } from './draft-page';

const DRAFTS = {
  'draft-1': marketplaceDraft,
  'draft-update': updateDraft,
  'draft-upload': uploadDraft,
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
  title: 'Pages/Catalogs/Preview',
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
        data: { path: url.searchParams.get('file'), content: FILE_TEXT },
      }),
      'GET /api/skills/drafts/:id/plugins/:name': ({ url }: MockRequest) => {
        const name = url.pathname.split('/').pop()!;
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

export const Expired: Story = { args: { id: 'gone' } };
