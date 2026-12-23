/** @tier 3 — catalogs-scoped. What a bundle holds, in words, and what of it a harness will not use. */

import type { BundlePlugin, HarnessId, PluginSummary, SkillBundle } from '@keelgate/shared/api';
import { bundleSkillTitle } from '../_types';
import { HARNESS_IDS, HARNESS_LABEL } from './plugin-words';
import { plural } from './skill-format';

/** skills-service's limits on a bundle. */
export const MAX_BUNDLE_PLUGINS = 20;

export const pluginKey = (p: { source: string; name: string }) => `${p.source}/${p.name}`;

export const pluginsOf = (bundle: Pick<SkillBundle, 'plugins'>) => bundle.plugins ?? [];

export const pluginTitle = (p: { title: string; name: string }) => p.title || p.name;

/** "2 plugins, 4 skills". */
export function itemCount(bundle: Pick<SkillBundle, 'plugins' | 'skills'>): string {
  const plugins = pluginsOf(bundle).length;
  const skills = bundle.skills.length;
  const words = [
    ...(plugins ? [plural(plugins, 'plugin')] : []),
    ...(skills ? [plural(skills, 'skill')] : []),
  ];
  return words.join(', ') || 'Nothing yet';
}

/** Plugins first, as they bring the most. */
export const itemNames = (bundle: Pick<SkillBundle, 'plugins' | 'skills'>) => [
  ...pluginsOf(bundle).map(pluginTitle),
  ...bundle.skills.map(bundleSkillTitle),
];

export interface PluginNotes {
  plugin: BundlePlugin;
  /** What the harness does not use, such as "2 hooks". */
  leftOut: string[];
  /** Programs nobody accepted. */
  waiting: number;
}

/** Per plugin of the bundles, what an agent of this harness will not get as the plugin has it. */
export function harnessNotes(
  bundles: Pick<SkillBundle, 'plugins'>[],
  harness: HarnessId,
): PluginNotes[] {
  const plugins = new Map(bundles.flatMap(pluginsOf).map((p) => [pluginKey(p), p]));
  return [...plugins.values()]
    .map((plugin) => ({
      plugin,
      leftOut: plugin.uses[harness] ?? [],
      waiting: plugin.toAccept[harness] ?? 0,
    }))
    .filter((n) => n.leftOut.length > 0 || n.waiting > 0 || n.plugin.missing);
}

const listed = (items: string[]) =>
  items.length < 2 ? (items[0] ?? '') : `${items.slice(0, -1).join(', ')} and ${items.at(-1)}`;

/** "Code Review loses 4 hooks on Codex." */
export const lossOn = (harness: HarnessId, leftOut: string[], subject = 'This plugin') =>
  `${subject} loses ${listed(leftOut)} on ${HARNESS_LABEL[harness]}.`;

/** Every harness's loss of one plugin in one sentence; null when none loses anything. */
export function lossLine(plugin: BundlePlugin): string | null {
  // Harnesses that lose the same are named together.
  const groups = new Map<string, HarnessId[]>();
  for (const harness of HARNESS_IDS) {
    const lines = plugin.uses[harness];
    if (!lines?.length) continue;
    const what = listed(lines);
    groups.set(what, [...(groups.get(what) ?? []), harness]);
  }
  const parts = [...groups].map(
    ([what, harnesses]) => `${what} on ${listed(harnesses.map((h) => HARNESS_LABEL[h]))}`,
  );
  return parts.length ? `This plugin loses ${parts.join(', and ')}.` : null;
}

/** A bundle plugin's remote servers as the list counts them; one that cannot be connected waits for nobody. */
export function serverCounts({ servers }: Pick<BundlePlugin, 'servers'>) {
  const count = (state: string) => servers.filter((s) => s.state === state).length;
  return {
    total: servers.length - count('impossible'),
    connected: count('connected'),
    changed: count('changed'),
  };
}

/** A plugin of the list as a bundle holds it, before the bundle is saved. */
export function toBundlePlugin(p: PluginSummary): BundlePlugin {
  const { source, name, title, version, commit, counts, programs } = p;
  // Only skills-service knows the rest, which it answers with the saved bundle.
  const rest = { skills: [], uses: {}, servers: [], toAccept: {}, missing: false };
  return { source, name, title, version, commit, counts, programs, ...rest };
}
