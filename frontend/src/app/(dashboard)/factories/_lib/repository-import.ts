// What a factory says about its repository and the parts it brings, in words.

import type {
  ImportKind,
  PlannedImportItem,
  RepositoryImport,
  RepositoryImportItem,
} from '@keelgate/shared/api';

const KIND: Record<ImportKind, [one: string, many: string]> = {
  environments: ['environment', 'environments'],
  agents: ['agent', 'agents'],
  triggers: ['trigger', 'triggers'],
};

export const IMPORT_KINDS = Object.keys(KIND) as ImportKind[];

const count = (n: number, [one, many]: [string, string]) => `${n} ${n === 1 ? one : many}`;

/** "2 environments, 9 agents, 11 triggers" */
export const kindCounts = (items: readonly { kind: ImportKind }[]): string =>
  IMPORT_KINDS.map((kind) => [kind, items.filter((i) => i.kind === kind).length] as const)
    .filter(([, n]) => n > 0)
    .map(([kind, n]) => count(n, KIND[kind]))
    .join(', ');

/** How the API names an item: "agents/po". */
export const itemKey = (item: { kind: ImportKind; name: string }) => `${item.kind}/${item.name}`;

/** "agent po" */
export const itemName = (item: { kind: ImportKind; name: string }) =>
  `${KIND[item.kind][0]} ${item.name}`;

export const ACTION_WORDS: Record<PlannedImportItem['action'], string> = {
  create: 'New',
  update: 'Changes',
  unchanged: 'No change',
  take_over: 'Exists already',
  conflict: 'Name taken',
  delete: 'Removed',
};

/** The server writes its messages in lower case. */
export const sentence = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);

/** Why a repository could not be read, one problem a line. The page says already that it could not. */
export const errorLines = (error: string): string[] =>
  error
    .replace(/^the repository cannot be imported: /, '')
    .split('\n')
    .map((line) => (line.startsWith('keelgate.yml') ? line : sentence(line)));

export const shortCommit = (commit: string) => commit.slice(0, 7);

/** The items the last sync did not apply. One that waits for another try is not a problem yet. */
export const refusedItems = (imp: RepositoryImport): RepositoryImportItem[] =>
  imp.items.filter((i) => !['Projected', 'Pending'].includes(i.outcome));

/** The items to say something about: those that were refused, and those that wait and say for what. */
export const notedItems = (imp: RepositoryImport): RepositoryImportItem[] =>
  imp.items.filter((i) => i.outcome !== 'Projected' && (i.outcome !== 'Pending' || i.message));

/** The ids of the items of a kind that exist here. */
export const appliedIds = (imp: RepositoryImport, kind: ImportKind): ReadonlySet<string> =>
  new Set(imp.items.flatMap((i) => (i.kind === kind && i.id ? [i.id] : [])));

export type ImportState = 'error' | 'refused' | 'working' | 'synced';

export function importState(imp: RepositoryImport): ImportState {
  if (imp.error) return 'error';
  if (refusedItems(imp).length > 0) return 'refused';
  return imp.settled ? 'synced' : 'working';
}
