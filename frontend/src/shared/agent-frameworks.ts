import type { ModelObject } from './api';

// Supported agent harnesses. Maintained by hand; keep in step with
// backend/internal/platform/harnesses/harnesses.go when adding a harness.
export const AGENT_FRAMEWORKS = [
  { id: 'claude-code', label: 'Claude Code', description: "Anthropic's agentic coding harness." },
  { id: 'codex', label: 'Codex', description: "OpenAI's coding agent runtime." },
  { id: 'evo', label: 'Evo Harness', description: 'Open-source coding agent, for any model.' },
] as const;

export type AgentFramework = (typeof AGENT_FRAMEWORKS)[number]['id'];

export const FRAMEWORK_LABELS: Record<string, string> = {
  'claude-code': 'Claude Code',
  codex: 'Codex',
  evo: 'Evo Harness',
};

/** What Add provider calls the choice that connects models for a harness. */
export const FRAMEWORK_PROVIDERS: Record<string, string> = {
  'claude-code': 'Claude',
  codex: 'OpenAI',
  evo: 'Evo Harness',
};

/**
 * Whether agents of a harness run on a model. The gateway says which do, by the model's provider;
 * one that says nothing yet leaves every model on offer.
 */
export const runsOn = (model: Pick<ModelObject, 'harnesses'>, framework: string): boolean =>
  model.harnesses?.includes(framework) ?? true;

/** The models agents of a harness run on, and the one that is chosen now whatever it is. */
export const modelsForFramework = (models: ModelObject[], framework: string, chosen: string) =>
  models.filter((m) => m.id === chosen || runsOn(m, framework));
