/**
 * @tier 2 — keelgate-domain-aware: coding harnesses, model providers and model vendors. Used by:
 * agents, runs, model-gateway, mcp-gateway.
 */

import type { ReactNode } from 'react';
import { Icon, Stack, type IconName, type IconSize } from '@keelgate/hades';

/** Harness ids, InferenceProvider types and model families, as the API spells them. */
const MARKS: Record<string, IconName> = {
  'claude-code': 'claude-code',
  codex: 'codex',
  opencode: 'opencode',
  cursor: 'cursor',
  claude: 'claude',
  anthropic: 'anthropic',
  openai: 'openai',
  bedrock: 'bedrock',
  azure: 'azure',
  vertexai: 'vertex-ai',
  google: 'gemini',
  gemini: 'gemini',
  openrouter: 'openrouter',
  amazon: 'nova',
  meta: 'meta',
  ollama: 'ollama',
  mistral: 'mistral',
  deepseek: 'deepseek',
  googlegenai: 'gemini',
  foundry: 'azure',
  qwencloud: 'qwen',
  xiaomi: 'xiaomi-mimo',
  zai: 'zai',
  zhipuai: 'zai',
  kimi: 'kimi',
  moonshot: 'kimi',
  xai: 'grok',
  nvidia: 'nvidia',
};

/**
 * The mark of a harness, a provider or a model family. A provider may carry its resource name
 * ('bedrock:aus'); a compatible endpoint takes the mark its resource name gives
 * ('compatible:openrouter'). A name with no known mark has none.
 */
export function brandIcon(name: string): IconName | undefined {
  const [type = '', resource = ''] = name.toLowerCase().split(':');
  return MARKS[type] ?? MARKS[resource];
}

export interface BrandMarkProps {
  /** A harness id, a provider or a model family. */
  name: string;
  size?: IconSize;
  /** Drawn for a name with no known mark, so that the names of a list stay in line. */
  fallback?: IconName | undefined;
}

/** The mark on its own, for beside the written name, which is why it has no label. */
export function BrandMark({ name, size = 'sm', fallback }: BrandMarkProps) {
  const icon = brandIcon(name);
  if (icon) return <Icon name={icon} size={size} />;
  return fallback ? <Icon name={fallback} size={size} color="subtle" /> : null;
}

export interface ModelMarkProps {
  /** The model's family, or its provider when it names none. */
  family: string;
}

/** The mark of a model in a list: Anthropic's models carry Claude's own. */
export function ModelMark({ family }: ModelMarkProps) {
  return <BrandMark name={family === 'anthropic' ? 'claude' : family} fallback="cpu" />;
}

export interface BrandedProps extends BrandMarkProps {
  /** The written name. */
  children: ReactNode;
}

/** A written name with its mark before it. */
export function Branded({ name, size = '2xs', fallback, children }: BrandedProps) {
  return (
    <Stack direction="horizontal" align="center" gap="snug" minWidth="none">
      <BrandMark name={name} size={size} fallback={fallback} />
      {children}
    </Stack>
  );
}
