// Whether an edit takes access away, which the platform applies at once, to open runs too.

import { hasScopeCovering } from '@keelgate/lib/permissions';
import type { Connector, ConnectivityMode, Environment } from '@keelgate/shared/api';
import type { AgentEnvironment } from '../_types';

interface Access {
  mcpTools: string[];
  connectors: Connector[];
  connectivityMode: ConnectivityMode;
  /** One host per line, as the form holds them. */
  connectivityHosts: string;
  environments: AgentEnvironment[];
}

const gone = (before: string[], after: string[]) => before.some((item) => !after.includes(item));

function narrows(before: Connector, after: Connector | undefined): boolean {
  if (!after) return true;
  if (gone(before.actions, after.actions)) return true;
  // No resources means every resource.
  const now = after.resources ?? [];
  if (now.length === 0) return false;
  const was = before.resources ?? [];
  return was.length === 0 || gone(was, now);
}

/** The hosts the agent may reach itself; null is every host. */
const hosts = ({ connectivityMode, connectivityHosts }: Access): string[] | null =>
  connectivityMode === 'open'
    ? null
    : connectivityMode === 'whitelist'
      ? connectivityHosts
          .split('\n')
          .map((h) => h.trim())
          .filter(Boolean)
      : [];

export function removesAccess(before: Access, after: Access, catalogue: Environment[]): boolean {
  const had = hosts(before);
  const has = hosts(after);
  const lostHost = has !== null && (had === null || gone(had, has));
  // A detached environment takes its hosts and connections with it.
  const lostEnvironment = before.environments.some((attached) => {
    if (after.environments.some((e) => e.environment_id === attached.environment_id)) return false;
    const env = catalogue.find((e) => e.id === attached.environment_id);
    return !!env && (env.egress_hosts.length > 0 || env.connectors.length > 0);
  });
  return (
    // A grant another one still covers takes nothing away.
    before.mcpTools.some((scope) => !hasScopeCovering(after.mcpTools, scope)) ||
    before.connectors.some((c) =>
      narrows(
        c,
        after.connectors.find((a) => a.connection === c.connection),
      ),
    ) ||
    lostHost ||
    lostEnvironment
  );
}
