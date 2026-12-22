// What an agent's tool grants amount to beside the catalogue the tool list shows.

import type { McpCatalogTool } from '@keelgate/shared/api';

export interface Grants {
  servers: number;
  tools: number;
  /** Granted scopes that cover no tool the catalogue lists. */
  missing: string[];
}

/** The grants as the loaded catalogue shows them. */
export function readGrants(catalog: McpCatalogTool[], granted: string[]): Grants {
  const listed = new Map(catalog.map((t) => [t.scope, t.server_slug]));
  const held = granted.filter((scope) => listed.has(scope));
  // `mcp:github:repo:use` covers every tool under it, so it is not missing.
  const coversNone = (scope: string) => {
    const prefix = scope.slice(0, -'use'.length);
    return !catalog.some((t) => t.scope.startsWith(prefix));
  };
  return {
    servers: new Set(held.map((scope) => listed.get(scope))).size,
    tools: held.length,
    missing: granted.filter((scope) => !listed.has(scope) && coversNone(scope)),
  };
}

/** The grants by their own names, while there is no catalogue to check them against. */
export function grantedCounts(granted: string[]): Grants {
  return {
    servers: new Set(granted.map((scope) => scope.split(':')[1])).size,
    tools: granted.length,
    missing: [],
  };
}
