// What an agent's tool grants amount to beside the catalogue the tool list shows. A grant covers a
// tool by the platform's own rule, so `mcp:github:repo:use` grants every tool under `repo`.

import { scopeCovers } from '@keelgate/lib/permissions';
import type { McpCatalogTool } from '@keelgate/shared/api';

export interface Grants {
  servers: number;
  tools: number;
  /** Granted scopes that cover no tool the catalogue lists. */
  missing: string[];
}

/**
 * The broadest grant over a group or a server that covers the tool's scope, or undefined when only
 * its own scope could. A tool under such a grant stays granted whatever its own scope says.
 */
export function groupGrant(granted: string[], scope: string): string | undefined {
  return granted
    .filter((g) => g !== scope && scopeCovers(g, scope))
    .sort((a, b) => a.length - b.length)[0];
}

/** How far down a grant reaches: 0 every server, 1 one server, 2 or more a group of its tools. */
export const grantLevel = (grant: string) => grant.split(':').length - 2;

/** The grants over more than one tool's own scope that cover one of `scopes`. */
export function groupGrantsOver(granted: string[], scopes: string[]): string[] {
  return granted.filter((g) => scopes.some((s) => s !== g && scopeCovers(g, s)));
}

/** The grants as the loaded catalogue shows them. */
export function readGrants(catalog: McpCatalogTool[], granted: string[]): Grants {
  const held = catalog.filter((t) => granted.some((g) => scopeCovers(g, t.scope)));
  return {
    servers: new Set(held.map((t) => t.server_slug)).size,
    tools: held.length,
    missing: granted.filter((g) => !catalog.some((t) => scopeCovers(g, t.scope))),
  };
}
