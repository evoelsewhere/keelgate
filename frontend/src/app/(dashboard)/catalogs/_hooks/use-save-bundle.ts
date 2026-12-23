'use client';

import { useCallback, useState } from 'react';
import type { BundlePlugin, BundleSkill, SkillBundle } from '@keelgate/shared/api';
import { pluginKey, pluginsOf } from '../_components/bundle-items';
import { createBundle, updateBundle } from '../_services/skills-api';
import { bundleRefs, pluginRefs, skillKey } from '../_types';

type BundleDraft = Pick<SkillBundle, 'slug' | 'name' | 'description' | 'skills' | 'plugins'>;

function difference(skills: BundleSkill[], other: BundleSkill[]) {
  const keys = new Set(other.map(skillKey));
  const refs = bundleRefs(skills.filter((s) => !keys.has(skillKey(s))));
  return refs.length ? refs : undefined;
}

function pluginDifference(plugins: BundlePlugin[], other: BundlePlugin[]) {
  const keys = new Set(other.map(pluginKey));
  const refs = pluginRefs(plugins.filter((p) => !keys.has(pluginKey(p))));
  return refs.length ? refs : undefined;
}

export function useSaveBundle() {
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const save = useCallback(async (draft: BundleDraft, editing?: SkillBundle) => {
    setPending(true);
    setError(null);
    const name = draft.name.trim();
    const description = draft.description.trim();
    // Reads omit absent refs. Send only changes to the fields and memberships the editor saw.
    const result = editing
      ? await updateBundle(editing.slug, {
          name: editing.name === name ? undefined : name,
          description: editing.description === description ? undefined : description,
          add_skills: difference(draft.skills, editing.skills),
          remove_skills: difference(editing.skills, draft.skills),
          add_plugins: pluginDifference(pluginsOf(draft), pluginsOf(editing)),
          remove_plugins: pluginDifference(pluginsOf(editing), pluginsOf(draft)),
        })
      : await createBundle({
          slug: draft.slug,
          name,
          description,
          skills: bundleRefs(draft.skills),
          ...(pluginsOf(draft).length && { plugins: pluginRefs(pluginsOf(draft)) }),
        });
    setPending(false);
    setError(result.error?.message ?? null);
    return result.data;
  }, []);

  return { pending, error, save };
}
