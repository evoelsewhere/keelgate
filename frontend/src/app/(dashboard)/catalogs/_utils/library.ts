/** The library as one list: what is in it, who has what, and one page of it under the filters. */

import type { BundlePlugin, PluginSummary, SkillSummary } from '@keelgate/shared/api';
import {
  PAGE_SIZE,
  skillKey,
  type BundleRow,
  type LibraryBrowse,
  type LibraryItem,
  type LibraryPage,
} from '../_types';

type SkillRef = { marketplace: string; path: string };
type Holder = { slug: string; name: string };

const pluginKeyOf = (p: { source: string; name: string }) => `plugin:${p.source}/${p.name}`;
const skillKeyOf = (s: SkillRef) => `skill:${skillKey(s)}`;

/** The bundles that bring each item, by its key. A plugin in a bundle brings its skills too. */
function holdersOf(bundles: BundleRow[]): Map<string, BundleRow[]> {
  const holders = new Map<string, BundleRow[]>();
  for (const bundle of bundles) {
    const plugins = bundle.plugins ?? [];
    const keys = new Set([
      ...plugins.map(pluginKeyOf),
      ...bundle.skills.map(skillKeyOf),
      ...plugins.flatMap((p) => p.skills.map(skillKeyOf)),
    ]);
    for (const key of keys) holders.set(key, [...(holders.get(key) ?? []), bundle]);
  }
  return holders;
}

/** The plugin through which a bundle brings a skill; undefined where the bundle holds the skill itself. */
export function pluginOf(bundle: BundleRow, skill: SkillRef): BundlePlugin | undefined {
  const key = skillKey(skill);
  if (bundle.skills.some((s) => skillKey(s) === key)) return undefined;
  return bundle.plugins?.find((p) => p.skills.some((s) => skillKey(s) === key));
}

const named = ({ slug, name }: Holder): Holder => ({ slug, name });

/** Agents get skills and plugins through bundles, so an agent has what one of its bundles brings. */
function agentsOf(bundles: BundleRow[]): Holder[] | null {
  const agents = new Map<string, Holder>();
  for (const bundle of bundles) {
    if (!bundle.agents) return null;
    for (const agent of bundle.agents) agents.set(agent.slug, named(agent));
  }
  return [...agents.values()].sort((a, b) => titleOrder(a.name, b.name));
}

const collator = new Intl.Collator('en', { sensitivity: 'base' });
/** By title as a person sorts, then by the bytes, so that the order is the same on every page. */
const titleOrder = (a: string, b: string) => collator.compare(a, b) || (a < b ? -1 : a > b ? 1 : 0);

/**
 * Skills and plugins as one list in title order, each once. `bundles` is null while they cannot be
 * read: who has an item is then unknown.
 */
export function libraryItems(
  skills: SkillSummary[],
  plugins: PluginSummary[],
  bundles: BundleRow[] | null,
): LibraryItem[] {
  const holders = bundles && holdersOf(bundles);
  // With no bundle at all nobody has anything, which is known.
  const agentsKnown = !!bundles && bundles.every((b) => b.agents);
  const has = (key: string) => {
    const holding = holders?.get(key) ?? [];
    return {
      key,
      bundles: holders && holding.map(named),
      agents: agentsKnown ? agentsOf(holding) : null,
    };
  };
  const items = new Map<string, LibraryItem>();
  for (const plugin of plugins) {
    const base = has(pluginKeyOf(plugin));
    const { source, description } = plugin;
    const title = plugin.title || plugin.name;
    items.set(base.key, { ...base, kind: 'plugin', title, description, source, plugin });
  }
  for (const skill of skills) {
    const base = has(skillKeyOf(skill));
    const { title, description, marketplace: source } = skill;
    items.set(base.key, { ...base, kind: 'skill', title, description, source, skill });
  }
  return [...items.values()].sort(
    (a, b) => titleOrder(a.title, b.title) || titleOrder(a.key, b.key),
  );
}

/**
 * One page of the items under the filters. The search has been applied to them already. Each filter
 * counts what it would show under the other ones, so its numbers say what a press on it gives. A
 * page past the end is the last one.
 */
export function libraryPage(
  items: LibraryItem[],
  browse: LibraryBrowse,
  favourites: readonly string[],
): Omit<LibraryPage, 'failures' | 'usageKnown'> {
  const keys = new Set(favourites);
  const shows = (item: LibraryItem) => {
    if (browse.show === 'favourites')
      return item.kind === 'skill' && keys.has(skillKey(item.skill));
    if (browse.show === 'used') return !!item.agents?.length;
    if (browse.show === 'unused') return item.agents?.length === 0;
    return true;
  };
  const ofKind = (item: LibraryItem) => !browse.kind || item.kind === browse.kind;
  const ofSource = (item: LibraryItem) => !browse.source || item.source === browse.source;

  const shown = items.filter(shows);
  const kinds = { skill: 0, plugin: 0 };
  for (const item of shown.filter(ofSource)) kinds[item.kind] += 1;
  const sources: Record<string, number> = {};
  for (const item of shown.filter(ofKind)) sources[item.source] = (sources[item.source] ?? 0) + 1;

  const matched = shown.filter((item) => ofKind(item) && ofSource(item));
  const lastPage = Math.max(1, Math.ceil(matched.length / PAGE_SIZE));
  const offset = (Math.min(browse.page, lastPage) - 1) * PAGE_SIZE;
  return {
    items: matched.slice(offset, offset + PAGE_SIZE),
    total: matched.length,
    offset,
    kinds,
    sources,
  };
}
