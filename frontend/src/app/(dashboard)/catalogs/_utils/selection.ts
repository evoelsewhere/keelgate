/** What a person has chosen of a preview, and the accept request it makes. */

import type { AcceptSkillDraftRequest, SkillDraft, SkillDraftPlugin } from '@keelgate/shared/api';

/** skills-service takes at most this many plugins of other repositories in one import. */
export const MAX_EXTERNAL_PLUGINS = 20;
/** The most skills a bundle holds. */
export const MAX_BUNDLE_SKILLS = 50;

/** A plugin taken whole, or the skills at these paths. */
export type Choice = { whole: true; bundle: boolean } | { whole: false; skills: string[] };

export type Selection = Readonly<Record<string, Choice>>;

export const importable = (plugin: SkillDraftPlugin) =>
  plugin.skills.filter((s) => !s.problem && s.status !== 'removed');

/** Whether a harness uses a part of the plugin beside its skills, which makes it worth taking alone. */
export const hasUsableParts = (plugin: SkillDraftPlugin) =>
  !!plugin.components?.some((c) => !c.problem && c.uses.some((u) => u.state !== 'no'));

export const WHOLE: Choice = { whole: true, bundle: true };

/** The plugin's choice changed by one skill's checkbox. */
export function toggleSkill(
  plugin: SkillDraftPlugin,
  choice: Choice | undefined,
  path: string,
): Choice | undefined {
  const all = importable(plugin).map((s) => s.path);
  const chosen = !choice ? [] : choice.whole ? all : choice.skills;
  const next = chosen.includes(path) ? chosen.filter((p) => p !== path) : [...chosen, path];
  if (next.length === 0) return undefined;
  // Every skill again is the plugin taken whole, which follows its added and removed skills.
  return next.length === all.length ? WHOLE : { whole: false, skills: next };
}

export function withChoice(
  selection: Selection,
  name: string,
  choice: Choice | undefined,
): Selection {
  const next = { ...selection };
  if (choice) next[name] = choice;
  else delete next[name];
  return next;
}

/** The skills an accept would take from the plugins read so far. */
export function chosenSkills(draft: SkillDraft, selection: Selection) {
  return draft.plugins.flatMap((plugin) => {
    const choice = selection[plugin.name];
    if (!choice || !plugin.read) return [];
    return importable(plugin).filter((s) => choice.whole || choice.skills.includes(s.path));
  });
}

/** Names that two chosen skills share, which one bundle cannot tell apart. */
export function duplicateNames(draft: SkillDraft, selection: Selection): string[] {
  const names = chosenSkills(draft, selection).map((s) => s.name);
  return [...new Set(names.filter((name, i) => names.indexOf(name) !== i))];
}

/** Chosen plugins that another repository holds. */
export function externalCount(draft: SkillDraft, selection: Selection): number {
  const own = draft.source.repository?.toLowerCase();
  return draft.plugins.filter(
    (p) => selection[p.name] && p.repository && p.repository.toLowerCase() !== own,
  ).length;
}

/** Why the choice cannot be imported yet, or null. */
export function selectionProblem(draft: SkillDraft, selection: Selection): string | null {
  const chosen = draft.plugins.filter((p) => selection[p.name]);
  if (chosen.length === 0) return 'Choose a plugin or a skill.';
  const unread = chosen.filter((p) => !p.read);
  if (unread.length > 0) return 'Chosen plugins are still being read.';
  const empty = chosen.find((p) => importable(p).length === 0 && !hasUsableParts(p));
  if (empty) return `${empty.name} has nothing that can be imported. Clear its box.`;
  if (externalCount(draft, selection) > MAX_EXTERNAL_PLUGINS) {
    return `One import takes up to ${MAX_EXTERNAL_PLUGINS} plugins from other repositories.`;
  }
  return null;
}

/** The ids of the programs a person ticked "Accept now" for, by plugin. */
export type Accepted = Readonly<Record<string, readonly string[]>>;

/** The ticked programs of a plugin with the digests that were shown. */
export function acceptedPrograms(plugin: SkillDraftPlugin, ids: readonly string[] = []) {
  return (plugin.components ?? []).flatMap((c) =>
    ids.includes(c.id) && c.acceptance ? [{ id: c.id, digest: c.acceptance.digest }] : [],
  );
}

/** The plugins of the accept request. */
export function chosenPlugins(
  draft: SkillDraft,
  selection: Selection,
  accepted: Accepted = {},
): NonNullable<AcceptSkillDraftRequest['plugins']> {
  return draft.plugins.flatMap<NonNullable<AcceptSkillDraftRequest['plugins']>[number]>(
    (plugin) => {
      const choice = selection[plugin.name];
      if (!choice) return [];
      // Single skills bring none of the plugin's programs.
      if (!choice.whole) return [{ name: plugin.name, skills: choice.skills }];
      const programs = acceptedPrograms(plugin, accepted[plugin.name]);
      return [
        {
          name: plugin.name,
          ...(plugin.plugin && !choice.bundle && { bundle: false }),
          ...(programs.length && { programs }),
        },
      ];
    },
  );
}
