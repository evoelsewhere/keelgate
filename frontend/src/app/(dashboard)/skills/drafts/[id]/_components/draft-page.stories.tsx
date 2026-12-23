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

const meta: Meta<typeof DraftPage> = {
  title: 'Pages/Skills/Preview',
  component: DraftPage,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/skills/drafts/draft-1' } },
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

export const Update: Story = { args: { id: 'draft-update', origin: { source: 'acme-tools' } } };

export const Upload: Story = { args: { id: 'draft-upload', origin: { upload: true } } };

export const Expired: Story = { args: { id: 'gone' } };
