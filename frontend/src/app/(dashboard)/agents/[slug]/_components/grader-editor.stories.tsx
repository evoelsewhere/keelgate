import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { mockApi } from '@keelgate/storybook/mock-api';
import { GraderEditor } from './grader-editor';
import { graderFleet } from './agent-grades-mock-data';

const MODELS = {
  models: [
    { model: 'openai/system-one', display_name: 'System One', kind: 'decision' },
    { model: 'openai/system-one-mini', display_name: 'System One mini', kind: 'decision' },
    { model: 'acme/chat-large', display_name: 'Chat Large', kind: 'chat' },
  ],
};

/** The Grader editor, over mock models. */
const meta: Meta<typeof GraderEditor> = {
  component: GraderEditor,
  parameters: { layout: 'fullscreen', nextjs: { appDirectory: true } },
  decorators: [mockApi({ 'GET /api/agents/types/:id/grader-models': MODELS })],
  args: { agentTypeId: 'at-1', onClose: () => {}, onSaved: () => {} },
};

export default meta;
type Story = StoryObj<typeof GraderEditor>;

export const New: Story = {};

export const Edit: Story = {
  args: {
    grader: { ...graderFleet().detail['summary-accurate']!, origin: 'console', revision: 2 },
  },
};

/** A Grader that asks a chat model: the hint says how its confidence is read. */
export const ChatModel: Story = {
  args: {
    grader: {
      ...graderFleet().detail['ci-read']!,
      model: 'acme/chat-large',
      origin: 'console',
      revision: 2,
    },
  },
};

export const NoModels: Story = {
  decorators: [mockApi({ 'GET /api/agents/types/:id/grader-models': { models: [] } })],
};

export const Refused: Story = {
  decorators: [
    mockApi({
      'GET /api/agents/types/:id/grader-models': MODELS,
      'POST /api/agents/types/:id/graders': () =>
        new Response(
          JSON.stringify({
            code: 'invalid_grader',
            message: 'question: is required',
            details: {
              errors: [
                { question: null, field: 'description', message: 'is required' },
                { question: 0, field: 'question', message: 'is required' },
              ],
            },
          }),
          { status: 422 },
        ),
    }),
  ],
  play: async () => {
    const dialog = within(await within(document.body).findByRole('dialog'));
    await userEvent.click(dialog.getByRole('button', { name: 'Create Grader' }));
  },
};
