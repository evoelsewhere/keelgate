import type { Meta, StoryObj } from '@storybook/react';
import { Stack, Text } from '@keelgate/hades';
import { Branded } from './brand-mark';

/**
 * The mark of a coding harness, a model provider or a model vendor, before its written name. A name
 * with no known mark is written alone.
 */
const meta: Meta<typeof Branded> = {
  title: 'App/Atoms/BrandMark',
  component: Branded,
  tags: ['autodocs'],
};
export default meta;

type Story = StoryObj<typeof Branded>;

const NAMES = [
  ['claude-code', 'Claude Code'],
  ['codex', 'Codex'],
  ['opencode', 'OpenCode'],
  ['cursor', 'Cursor'],
  ['claude', 'Claude'],
  ['anthropic', 'Anthropic'],
  ['openai', 'OpenAI'],
  ['bedrock:aus', 'AWS Bedrock: aus'],
  ['azure', 'Azure OpenAI'],
  ['vertexai', 'Vertex AI'],
  ['gemini', 'Gemini'],
  ['compatible:openrouter', 'Compatible endpoint: openrouter'],
  ['amazon', 'Amazon Nova'],
  ['meta', 'Meta'],
  ['compatible:ollama', 'Compatible endpoint: ollama'],
  ['mistral', 'Mistral'],
  ['deepseek', 'DeepSeek'],
  ['compatible:qwencloud', 'Compatible endpoint: qwencloud'],
  ['compatible:xiaomi', 'Compatible endpoint: xiaomi'],
  ['compatible:zai', 'Compatible endpoint: zai'],
  ['compatible:kimi', 'Compatible endpoint: kimi'],
  ['compatible:xai', 'Compatible endpoint: xai'],
  ['compatible:nvidia', 'Compatible endpoint: nvidia'],
  ['compatible:local-models', 'Compatible endpoint: local-models'],
] as const;

export const All: Story = {
  render: () => (
    <Stack gap="cozy" padding="comfortable">
      {NAMES.map(([name, label]) => (
        <Branded key={name} name={name} size="md">
          <Text size="supporting">{label}</Text>
        </Branded>
      ))}
    </Stack>
  ),
};
