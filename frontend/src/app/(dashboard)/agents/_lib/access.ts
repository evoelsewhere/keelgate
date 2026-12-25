/** How an agent's own scopes are sorted for reading: by what they open. */

export interface ScopesByKind {
  models: string[];
  mcpTools: string[];
  other: string[];
}

/** Each scope once, in the order given. */
export function scopesByKind(scopes: string[]): ScopesByKind {
  const kinds: ScopesByKind = { models: [], mcpTools: [], other: [] };
  for (const scope of new Set(scopes)) {
    const first = scope.split(':')[0];
    if (first === 'inference' || first === 'models') kinds.models.push(scope);
    else if (first === 'mcp') kinds.mcpTools.push(scope);
    else kinds.other.push(scope);
  }
  return kinds;
}
