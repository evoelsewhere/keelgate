import type { Meta, StoryObj } from '@storybook/react';
import { runStory, streamingRun } from '../_lib/run-page-mock-data';
import { RunShell } from './run-shell';

/**
 * A run while the agent works, with its events arriving as they do from a model: reasoning, words in
 * small pieces, calls that take a while. Reload the story to see it from the start.
 */
const meta: Meta<typeof RunShell> = {
  title: 'Pages/Agents/Run streaming',
  component: RunShell,
  parameters: {
    layout: 'fullscreen',
    nextjs: {
      appDirectory: true,
      navigation: { pathname: '/agents/code-reviewer/runs/3f2c9a10-5b7e-4d21-9c8a-6e1f0b7d2a44' },
    },
  },
};
export default meta;
type Story = StoryObj<typeof RunShell>;

const run = streamingRun();
const args = { slug: 'code-reviewer', runId: run.body.data.id };

/** From the first thought to the end of the answer, in about 14 seconds. */
export const Live: Story = { args, decorators: runStory([run]) };
