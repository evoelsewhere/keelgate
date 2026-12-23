/** @tier 3 — connections-scoped. A connection's actions, by the resource they act on. */

export interface ActionGroup {
  resource: string;
  /** "read, write". */
  verbs: string;
}

/** "contents:read" and "contents:write" are one resource with two verbs. */
export function groupActions(actions: readonly string[]): ActionGroup[] {
  const groups = new Map<string, string[]>();
  for (const action of actions) {
    const at = action.lastIndexOf(':');
    const resource = at > 0 ? action.slice(0, at) : action;
    const verbs = groups.get(resource) ?? [];
    verbs.push(at > 0 ? action.slice(at + 1) : 'allowed');
    groups.set(resource, verbs);
  }
  return [...groups]
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([resource, verbs]) => ({ resource, verbs: verbs.join(', ') }));
}

export const actionCount = (n: number): string =>
  n === 0 ? 'No actions' : `${n} ${n === 1 ? 'action' : 'actions'}`;
