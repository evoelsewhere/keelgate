// What an agent of a step works with, in words for the step's modal.

import type { AgentBudget, AgentType } from '@keelgate/shared/api';
import { fmtUsd, plural } from '@keelgate/utils';
import { connectionWords, toolWords } from '../../agents/_lib/config-words';

/** "claude-sonnet-5-6, high effort". */
export function modelWords(agent: Pick<AgentType, 'model_id' | 'reasoning_effort'>): string {
  const name = agent.model_id?.split('/').at(-1) ?? 'The default model';
  return agent.reasoning_effort ? `${name}, ${agent.reasoning_effort} effort` : name;
}

/** The environments by name, the default one first, or how many when their names cannot be read. */
export function environmentWords(
  attached: AgentType['environments'],
  names: ReadonlyMap<string, string> | null,
): string {
  if (!attached?.length) return 'The base image';
  if (!names) return plural(attached.length, 'environment', 'environments');
  return [...attached]
    .sort((a, b) => Number(b.is_default) - Number(a.is_default))
    .map((e) => names.get(e.environment_id) ?? 'Deleted environment')
    .join(', ');
}

/** "$10.00 a run, $100.00 a month", or null when no budget is known. */
export function limitWords(budget: AgentBudget | null | undefined): string | null {
  const parts = [
    budget?.per_run_limit_usd && `${fmtUsd(budget.per_run_limit_usd)} a run`,
    budget?.limit_usd &&
      `${fmtUsd(budget.limit_usd)} a ${budget.reset_cadence === 'weekly' ? 'week' : 'month'}`,
  ].filter(Boolean);
  return parts.length > 0 ? parts.join(', ') : null;
}

/** What it may use outside its sandbox, one line for each connection and one for its tools. */
export function accessLines(agent: Pick<AgentType, 'connectors' | 'mcp_tools'>): string[] {
  return [
    ...(agent.connectors ?? []).map(connectionWords),
    ...(agent.mcp_tools?.length ? [toolWords(agent.mcp_tools)] : []),
  ];
}
