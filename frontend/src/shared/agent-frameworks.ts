import type { APIDialect } from './api';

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

/** The API dialects each harness speaks to the gateway; a model with none of them cannot run its agents. */
export const FRAMEWORK_DIALECTS: Record<string, readonly APIDialect[]> = {
  'claude-code': ['anthropic'],
  codex: ['responses'],
  evo: ['anthropic', 'responses', 'openai'],
};
