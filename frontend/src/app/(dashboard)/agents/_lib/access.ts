/** How an agent's scopes are grouped for reading: by what they open. */

export interface AccessGroup {
  label: 'Models' | 'MCP tools' | 'Other';
  scopes: string[];
}

/** The groups in reading order, each keeping the scopes' order; a group with none is left out. */
export function groupScopes(scopes: string[]): AccessGroup[] {
  const groups: AccessGroup[] = [
    { label: 'Models', scopes: [] },
    { label: 'MCP tools', scopes: [] },
    { label: 'Other', scopes: [] },
  ];
  for (const scope of scopes) {
    const first = scope.split(':')[0];
    const at = first === 'inference' || first === 'models' ? 0 : first === 'mcp' ? 1 : 2;
    groups[at]!.scopes.push(scope);
  }
  return groups.filter((group) => group.scopes.length > 0);
}
