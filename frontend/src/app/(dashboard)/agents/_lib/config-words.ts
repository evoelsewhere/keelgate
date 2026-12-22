// An agent's configuration in words, where it is stated rather than edited.

import type { Connector, ConnectivityMode } from '@keelgate/shared/api';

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
