import type { Meta, StoryObj } from '@storybook/react';
import { Button } from '@keelgate/hades';
import { ClampedMarkdownCard } from './clamped-markdown-card';
import { PHONE } from './story-viewports';

const LONG = `# Review procedure

Read the change, then find its callers before judging it.

${Array.from(
  { length: 10 },
  (_, i) => `## Step ${i + 1}

Check one thing at a time, and write down what you found before moving on.
`,
).join('\n')}`;

/**
 * ClampedMarkdownCard
 *
 * Markdown with Rendered and Raw views and Copy. A body taller than the clamp fades out and
 * offers to show all its lines. On a phone the controls take a line of their own. The agent
 * Instructions card and the skill page's SKILL.md card use it.
 */
const meta: Meta<typeof ClampedMarkdownCard> = {
  title: 'App/Molecules/ClampedMarkdownCard',
  component: ClampedMarkdownCard,
  tags: ['autodocs'],
  parameters: { layout: 'padded' },
  args: { title: 'Instructions', description: '18 words', label: 'instructions' },
};
export default meta;
type Story = StoryObj<typeof ClampedMarkdownCard>;

export const Short: Story = {
  args: { content: 'Review the diff. **Greet** the author and summarise the change.' },
};

/** Taller than the clamp: the body fades, and a button shows all of its lines. */
export const Clamped: Story = { args: { content: LONG } };

/** At a phone width: the controls take their own line under the title. */
export const Phone: Story = { args: { content: LONG }, ...PHONE };

/** An extra header action after Copy. */
export const WithAction: Story = {
  args: {
    content: 'Review the diff.',
    actions: (
      <Button variant="ghost" size="sm">
        Edit
      </Button>
    ),
  },
};
