/**
 * The model and effort of one run: who may choose them, which models are offered, and what a start
 * request says. See docs/adr/2026-12-23-chat-composer.md, Decision 4.
 */

import { hasScopeCovering } from '@keelgate/lib/permissions';
import type { AgentTypeRow } from '@keelgate/app/(dashboard)/agents/_types';
import type { ModelObject, ReasoningEffort, StartRunRequest } from '@keelgate/shared/api';

/** The API dialect each harness speaks to the gateway; a model without it cannot run the agent. */
const DIALECT: Record<string, ModelObject['dialects'][number]> = {
  'claude-code': 'anthropic',
  codex: 'responses',
  opencode: 'openai',
};

function scopesFor(modelId: string | undefined): string[] | null {
  if (!modelId) return null;
  const [family, name, ...rest] = modelId.split('/');
  if (!family || !name || rest.length > 0) return null;
  return ['inference:invoke', `inference:${family}:${name}:use`];
}

/**
 * Whether the agent takes another model or effort: its owner allows it, and its inference scopes are
 * the ones its model gives. Scopes set by hand are kept exactly, so no run can add a model to them.
 */
export function takesRunChoice(agent: AgentTypeRow): boolean {
  const own = scopesFor(agent.modelId);
  if (agent.runModelChoice === 'fixed' || !own) return false;
  const held = new Set(agent.grantScopes.filter((s) => s.startsWith('inference:')));
  return held.size === own.length && own.every((s) => held.has(s));
}

/** The agent's own model first, then every other model the caller may use and the harness can call. */
export function offeredModels(
  models: ModelObject[],
  agent: AgentTypeRow,
  scopes: string[],
): ModelObject[] {
  const own = models.find((m) => m.id === agent.modelId) ?? unlisted(agent.modelId);
  const dialect = DIALECT[agent.frameworkKey];
  const others = models.filter(
    (m) =>
      m.id !== agent.modelId &&
      !!dialect &&
      m.dialects?.includes(dialect) &&
      (scopesFor(m.id)?.every((s) => hasScopeCovering(scopes, s)) ?? false),
  );
  return [own, ...others];
}

/** The agent's model when the caller's list lacks it, by the little its id says. */
function unlisted(id: string): ModelObject {
  const [family = '', name = id] = id.split('/');
  return {
    id,
    display_name: name,
    family,
    object: 'model',
    owned_by: '',
    status: 'available',
    dialects: [],
    capabilities: [],
  } as unknown as ModelObject;
}

export interface RunChoice {
  model: string;
  /** The effort the person chose, '' for the model's default; undefined while they have not. */
  effort?: ReasoningEffort | '' | undefined;
}

/** The effort the choice shows: the agent's own applies to the agent's own model only. */
export const effortOf = (choice: RunChoice, agent: AgentTypeRow): ReasoningEffort | '' =>
  choice.effort ?? (choice.model === agent.modelId ? (agent.reasoningEffort ?? '') : '');

/** What a start request says about a choice; nothing when it is what the agent does anyway. */
export function runFields(
  choice: RunChoice | null,
  agent: AgentTypeRow,
): Pick<StartRunRequest, 'model_id' | 'reasoning_effort'> {
  if (!choice) return {};
  const effort = choice.effort || undefined;
  if (choice.model === agent.modelId) {
    return effort && effort !== agent.reasoningEffort ? { reasoning_effort: effort } : {};
  }
  return { model_id: choice.model, ...(effort && { reasoning_effort: effort }) };
}
