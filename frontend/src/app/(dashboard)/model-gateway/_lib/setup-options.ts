/** What the Setup page offers for a tool, and what a key for it needs. */
import { hasScopeCovering } from '@keelgate/lib/permissions';
import type { APIDialect, ModelObject, ReasoningEffort } from '@keelgate/shared/api';
import { runsOn } from '@keelgate/shared/agent-frameworks';
import type { CliTool } from './cli-setup';

export interface SetupModel {
  /** `family/name`, as a request names it. */
  id: string;
  name: string;
  family: string;
  dialects: APIDialect[];
  harnesses?: string[] | undefined;
  /** The effort levels the model takes; empty when it takes none. */
  efforts: ReasoningEffort[];
}

/** The API each tool speaks to the gateway. */
const TOOL_API: Record<CliTool, APIDialect> = {
  'claude-code': 'anthropic',
  codex: 'responses',
  evo: 'openai',
};

export function toSetupModels(models: ModelObject[]): SetupModel[] {
  return models
    .filter((model) => model.status === 'available')
    .map((model) => ({
      id: model.id,
      name: model.display_name || model.id,
      family: model.family,
      dialects: model.dialects ?? [],
      harnesses: model.harnesses,
      efforts: model.reasoning_efforts ?? [],
    }));
}

export function modelsFor(tool: CliTool, models: SetupModel[]): SetupModel[] {
  return models.filter((model) => model.dialects.includes(TOOL_API[tool]) && runsOn(model, tool));
}

export function keyScopes(family: string): string[] {
  return ['inference:invoke', 'inference:list', `inference:${family}:use`];
}

/** The scopes a key for this family needs that the person cannot give. */
export function missingScopes(held: string[], family: string): string[] {
  return keyScopes(family).filter((scope) => !hasScopeCovering(held, scope));
}
