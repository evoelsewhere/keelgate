/** @tier 3 — profile-scoped. What the person may do, by resource. */

export interface PermissionSource {
  /** "Role platform-admin" or "Direct grant". */
  from: string;
  scopes: readonly string[];
  /** A grant's id, for the tooltip. */
  id?: string;
}

export interface PermissionRow {
  resource: string;
  /** "read, write". */
  can: string;
  from: string[];
  grantIds: string[];
}

export function permissionRows(sources: readonly PermissionSource[]): PermissionRow[] {
  const rows = new Map<string, { verbs: Set<string>; from: Set<string>; ids: Set<string> }>();
  for (const source of sources) {
    for (const scope of source.scopes) {
      const at = scope.lastIndexOf(':');
      const resource = at > 0 ? scope.slice(0, at) : scope;
      const verb = at > 0 ? scope.slice(at + 1) : 'allowed';
      const row = rows.get(resource) ?? { verbs: new Set(), from: new Set(), ids: new Set() };
      row.verbs.add(verb === '*' ? 'everything' : verb);
      row.from.add(source.from);
      if (source.id) row.ids.add(source.id);
      rows.set(resource, row);
    }
  }
  return [...rows]
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([resource, { verbs, from, ids }]) => ({
      resource,
      can: [...verbs].join(', '),
      from: [...from],
      grantIds: [...ids],
    }));
}
