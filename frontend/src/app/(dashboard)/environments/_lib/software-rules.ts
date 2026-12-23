/**
 * @tier 3 — environments-scoped. What a choice of software adds, what cannot run together and
 * what an agent is told about it. The rules follow the API's (D5 to D7 of the ADR).
 */

import type { SoftwareCatalog, SoftwareEntry, SoftwareSelection } from '@keelgate/shared/api';
import type { IconName } from '@keelgate/hades';
import { toAmount } from '../_components/environment-size';

/** The names of a team's own services start with this. */
export const CUSTOM_PREFIX = 'custom/';

const YOUR_SERVICES = 'custom';

const GROUPS: Record<string, { label: string; icon: IconName }> = {
  databases: { label: 'Databases', icon: 'database' },
  search: { label: 'Search and vectors', icon: 'search' },
  queues: { label: 'Queues', icon: 'layers' },
  'stand-ins': { label: 'Stand-ins for outside systems', icon: 'send' },
  browsers: { label: 'Browsers', icon: 'globe' },
  languages: { label: 'Languages', icon: 'code-2' },
  quality: { label: 'Quality and security', icon: 'shield-check' },
  infrastructure: { label: 'Infrastructure', icon: 'server' },
  documents: { label: 'Documents and media', icon: 'file-text' },
  [YOUR_SERVICES]: { label: 'Your services', icon: 'box' },
};

export const groupIcon = (entry: SoftwareEntry): IconName => GROUPS[groupOf(entry)]?.icon ?? 'box';

const groupOf = (entry: SoftwareEntry) =>
  entry.name.startsWith(CUSTOM_PREFIX) ? YOUR_SERVICES : entry.group;

/** The entries by group, in the catalogue's order, with a team's own services last. */
export function grouped(catalog: SoftwareCatalog, query: string) {
  const wanted = query.trim().toLowerCase();
  const order = [...catalog.groups, YOUR_SERVICES];
  for (const entry of catalog.software) {
    if (!order.includes(groupOf(entry))) order.push(groupOf(entry));
  }
  return order
    .map((group) => ({
      group,
      label: GROUPS[group]?.label ?? group,
      entries: catalog.software.filter(
        (entry) =>
          groupOf(entry) === group &&
          [entry.name, entry.label, entry.description, GROUPS[group]?.label ?? group].some((v) =>
            v.toLowerCase().includes(wanted),
          ),
      ),
    }))
    .filter((g) => g.entries.length > 0);
}

export const entryOf = (catalog: SoftwareCatalog | null, name: string) =>
  catalog?.software.find((e) => e.name === name);

/** The version a choice runs: its own while the catalogue has it, else the default. */
export function runsVersion(selection: SoftwareSelection, entry: SoftwareEntry): string {
  return entry.versions.some((v) => v.version === selection.version)
    ? selection.version!
    : entry.default_version;
}

export interface Item {
  entry: SoftwareEntry;
  selection: SoftwareSelection;
  version: string;
  /** Came with another entry. */
  implicit: boolean;
}

/** The entries of a choice, with the tools they use. A name the catalogue lacks is left out. */
export function resolve(selections: SoftwareSelection[], catalog: SoftwareCatalog | null): Item[] {
  const items: Item[] = [];
  const add = (selection: SoftwareSelection, implicit: boolean) => {
    const entry = entryOf(catalog, selection.name);
    if (!entry || items.some((i) => i.entry.name === entry.name)) return;
    items.push({ entry, selection, version: runsVersion(selection, entry), implicit });
  };
  for (const s of selections) add(s, false);
  // The list grows while it is walked, so a tool that uses a tool brings that one too.
  for (let n = 0; n < items.length; n++) {
    for (const use of items[n]!.entry.uses) add({ name: use }, true);
  }
  return items;
}

/** The memory a choice adds to the sandbox, in bytes: its services'. A tool takes none of its own. */
export function memoryOf(selection: SoftwareSelection, entry: SoftwareEntry): number {
  if (entry.kind !== 'service') return 0;
  const own = selection.memory ? toAmount('memory', selection.memory) * 2 ** 30 : Number.NaN;
  return Number.isFinite(own) ? own : entry.memory_bytes;
}

export const softwareBytes = (
  selections: SoftwareSelection[],
  catalog: SoftwareCatalog | null,
): number =>
  resolve(selections, catalog).reduce((sum, i) => sum + memoryOf(i.selection, i.entry), 0);

/** What the first use of one version downloads, zero when the server holds it or the size is not stated. */
export function downloadMb(entry: SoftwareEntry, version: string): number {
  const found = entry.versions.find((v) => v.version === version);
  return found && found.on_host !== true ? found.download_mb : 0;
}

export const isOnHost = (entry: SoftwareEntry, version: string) =>
  entry.versions.some((v) => v.version === version && v.on_host === true);

export const downloadTotal = (
  selections: SoftwareSelection[],
  catalog: SoftwareCatalog | null,
): number =>
  resolve(selections, catalog).reduce((sum, i) => sum + downloadMb(i.entry, i.version), 0);

export const formatDownload = (mb: number) =>
  mb >= 1000 ? `${Math.round(mb / 102.4) / 10} GB` : `${mb} MB`;

/** "PostgreSQL client", "Redis client and kubectl". */
export function listWords(words: string[]): string {
  if (words.length < 2) return words.join('');
  return `${words.slice(0, -1).join(', ')} and ${words.at(-1)}`;
}

export const usedLabels = (entry: SoftwareEntry, catalog: SoftwareCatalog) =>
  listWords(entry.uses.map((name) => entryOf(catalog, name)?.label ?? name));

/**
 * Why an entry cannot run beside the others that are chosen, or null when it can. Ports and
 * variables are compared. The catalogue answers only a service's first port.
 */
export function clash(
  entry: SoftwareEntry,
  selections: SoftwareSelection[],
  catalog: SoftwareCatalog,
): string | null {
  const others = resolve(
    selections.filter((s) => s.name !== entry.name),
    catalog,
  );
  for (const { entry: other } of others) {
    if (other.name === entry.name) continue;
    if (entry.port > 0 && other.port === entry.port) {
      return `Uses port ${entry.port}, as ${other.label} does.`;
    }
    const variable = entry.variables.find((v) => other.variables.includes(v));
    if (variable) return `Sets ${variable}, as ${other.label} does.`;
  }
  return null;
}

/** Why an environment may not name the entry at all. */
export function blocked(entry: SoftwareEntry): 'off' | 'terms' | null {
  if (entry.enabled) return null;
  return !entry.turned_off && entry.terms && !entry.terms_accepted ? 'terms' : 'off';
}

/** Why a chosen entry stops the environment from being saved, or null. */
export function selectionProblem(
  selection: SoftwareSelection,
  selections: SoftwareSelection[],
  catalog: SoftwareCatalog,
): string | null {
  const entry = entryOf(catalog, selection.name);
  if (!entry) return null;
  const why = blocked(entry);
  if (why === 'off') return `${entry.label} is turned off.`;
  if (why === 'terms') return `The terms of ${entry.label} are not accepted.`;
  return clash(entry, selections, catalog);
}

export const softwareInvalid = (
  selections: SoftwareSelection[],
  catalog: SoftwareCatalog | null,
): boolean =>
  catalog !== null && selections.some((s) => selectionProblem(s, selections, catalog) !== null);

/** Adds the entry at its default version, or takes it away. */
export function toggle(selections: SoftwareSelection[], entry: SoftwareEntry): SoftwareSelection[] {
  return selections.some((s) => s.name === entry.name)
    ? selections.filter((s) => s.name !== entry.name)
    : [...selections, { name: entry.name, version: entry.default_version }];
}

/** Changes one choice, adding it when it was not chosen. */
export function change(
  selections: SoftwareSelection[],
  name: string,
  next: Partial<SoftwareSelection>,
): SoftwareSelection[] {
  return selections.some((s) => s.name === name)
    ? selections.map((s) => (s.name === name ? { ...s, ...next } : s))
    : [...selections, { name, ...next }];
}

/** Moves choices off versions the catalogue no longer has, which a save would refuse. */
export function currentVersions(
  selections: SoftwareSelection[],
  catalog: SoftwareCatalog | null,
): SoftwareSelection[] {
  return selections.map((s) => {
    const entry = entryOf(catalog, s.name);
    return entry && s.version ? { ...s, version: runsVersion(s, entry) } : s;
  });
}

/** Whether two choices are the same software at the same versions and memory. */
export function sameSelection(a: SoftwareSelection[], b: SoftwareSelection[]): boolean {
  const key = (list: SoftwareSelection[]) =>
    list
      .map((s) => `${s.name}@${s.version ?? ''}:${s.memory ?? ''}`)
      .sort()
      .join('|');
  return key(a) === key(b);
}

const DOCKER_SENTENCE = 'Docker and `docker compose` do not exist here.';
const RESTART_SENTENCE =
  'When a service stops, call provision_sandbox: it starts the service again and says why it stopped.';

/**
 * What an agent will be told, built from the catalogue the way the API builds `agent_guide`. The
 * catalogue names a variable and not its value, so only the names show.
 */
export function guidePreview(
  selections: SoftwareSelection[],
  catalog: SoftwareCatalog | null,
): string {
  const items = resolve(selections, catalog);
  if (items.length === 0) return '';
  const services = items.filter((i) => i.entry.kind === 'service');
  const tools = items.filter((i) => i.entry.kind === 'tool');
  const lines = [
    '# Software in this sandbox',
    '',
    services.length > 0
      ? `${DOCKER_SENTENCE} The listed services take the place of a project's Compose file.`
      : DOCKER_SENTENCE,
  ];
  for (const { entry, version } of [...services, ...tools]) {
    lines.push('');
    lines.push(
      entry.kind === 'service'
        ? `## ${entry.label} ${version} on localhost:${entry.port}`
        : `## ${entry.label} ${version}`,
    );
    if (entry.commands.length > 0) lines.push(`Commands: ${entry.commands.join(', ')}`);
    if (entry.variables.length > 0) lines.push(`Variables: ${entry.variables.join(', ')}`);
    lines.push(entry.usage);
  }
  if (services.length > 0) lines.push('', RESTART_SENTENCE);
  return lines.join('\n');
}
