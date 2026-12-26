/** @tier 3 — skills-scoped. The dialog that adds skills and plugins. */

import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { bundlesPage } from './bundle-story-fixtures';
import { AddSkillsDialog } from './add-skills-dialog';
import { GITHUB_INTEGRATION } from './source-story-fixtures';
import { PHONE } from '@keelgate/components/story-viewports';

const meta: Meta<typeof AddSkillsDialog> = {
  title: 'Pages/Skills and plugins/Add',
  component: AddSkillsDialog,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/catalogs' } },
  },
  decorators: [
    bundlesPage({
      'GET /api/integrations': { data: { integrations: [GITHUB_INTEGRATION] } },
      'POST /api/skills/drafts': new Response(
        JSON.stringify({
          code: 'not_found',
          message:
            'The repository or ref was not found. A private repository needs a connected integration.',
        }),
        { status: 404 },
      ),
    }),
  ],
  args: { onClose: () => {} },
};
export default meta;
type Story = StoryObj<typeof AddSkillsDialog>;

export const Default: Story = {};

export const Phone: Story = { globals: PHONE };

export const UploadOnly: Story = { args: { uploadOnly: true } };

export const RepositoryNotFound: Story = {
  play: async ({ canvasElement }) => {
    const body = within(canvasElement.ownerDocument.body);
    await userEvent.type(await body.findByPlaceholderText('owner/repo'), 'acme/private');
    await userEvent.click(body.getByRole('button', { name: 'Preview' }));
  },
};
