// An agent's configuration in words, where it is stated rather than edited.

import type { Connector, ConnectivityMode } from '@keelgate/shared/api';
import { plural } from '@keelgate/utils';

/** "3 tools on 1 server", from the granted `mcp:<server>:<tool>:use` scopes. */
export function toolWords(scopes: string[]): string {
  if (scopes.length === 0) return 'None';
  const servers = new Set(scopes.map((s) => s.split(':')[1])).size;
  return `${plural(scopes.length, 'tool', 'tools')} on ${plural(servers, 'server', 'servers')}`;
}

/** What the tools form says it has granted so far. */
export function grantedWords(servers: number, tools: number): string {
  if (tools === 0) return 'No tools granted yet';
  return `${plural(servers, 'server', 'servers')}, ${plural(tools, 'tool', 'tools')} granted`;
}

/** The agent's budget; an empty amount is no budget. */
export function budgetWords(usd: string, cadence: string): string {
  return usd ? `$${usd} per ${cadence === 'weekly' ? 'week' : 'month'}` : 'No cap';
}

export function runBudgetWords(usd: string): string {
  return usd ? `$${usd} per run` : 'No cap';
}

/** The hosts an agent may reach directly; `hosts` is one per line, as the form holds them. */
export function networkWords(mode: ConnectivityMode, hosts: string): string {
  if (mode === 'open') return 'Any host';
  if (mode !== 'whitelist') return 'No direct network access';
  const listed = hosts
    .split('\n')
    .map((h) => h.trim())
    .filter(Boolean);
  return listed.join(', ') || 'No hosts listed';
}

/** "jira: read, write (limited to platform)". */
export function connectionWords(c: Connector): string {
  const limited = c.resources?.length ? ` (limited to ${c.resources.join(', ')})` : '';
  return `${c.connection}: ${c.actions.join(', ')}${limited}`;
}

/** A loop limit's two numbers, or what an agent without them takes. */
export function loopWords(on: boolean, warn: string, pause: string): string {
  return on ? `Warn after ${warn}, pause after ${pause}` : 'Platform default';
}
