'use client';

import { useCallback, useState } from 'react';
import type { BundlePlugin, BundleSkill, SkillBundle } from '@keelgate/shared/api';
import { deleteBundle, updateBundle, type FetchResult } from '../../../_services/skills-api';
import { bundleRefs, pluginRefs } from '../../../_types';

interface BundleState {
  bundle: SkillBundle;
  /** Shows a bundle the wizard saved. */
  replace(bundle: SkillBundle): void;
  /** Saves the bundle without `skill`. Resolves true once saved. */
  removeSkill(skill: BundleSkill): Promise<boolean>;
  /** As `removeSkill`, for a plugin. */
  removePlugin(plugin: BundlePlugin): Promise<boolean>;
  /** Deletes the bundle. Resolves true once deleted. */
  remove(): Promise<boolean>;
  pending: boolean;
  /** The last change's failure, cleared when the next one starts. */
  error: string | null;
  clearError(): void;
}

/** One bundle's page. The RSC page loads the bundle; each change goes through the BFF. */
export function useBundle(initial: SkillBundle): BundleState {
  const [bundle, setBundle] = useState(initial);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const run = useCallback(async <T>(write: () => Promise<FetchResult<T>>) => {
    setPending(true);
    setError(null);
    const result = await write();
    setPending(false);
    setError(result.error?.message ?? null);
    return result;
  }, []);

  const removeSkill = useCallback(
    async (skill: BundleSkill) => {
      const result = await run(() =>
        updateBundle(bundle.slug, { remove_skills: bundleRefs([skill]) }),
      );
      if (result.data) setBundle(result.data);
      return !result.error;
    },
    [bundle, run],
  );

  const removePlugin = useCallback(
    async (plugin: BundlePlugin) => {
      const result = await run(() =>
        updateBundle(bundle.slug, { remove_plugins: pluginRefs([plugin]) }),
      );
      if (result.data) setBundle(result.data);
      return !result.error;
    },
    [bundle.slug, run],
  );

  const remove = useCallback(async () => {
    const result = await run(() => deleteBundle(bundle.slug));
    return !result.error;
  }, [bundle.slug, run]);

  const clearError = useCallback(() => setError(null), []);

  return {
    bundle,
    replace: setBundle,
    removeSkill,
    removePlugin,
    remove,
    pending,
    error,
    clearError,
  };
}
