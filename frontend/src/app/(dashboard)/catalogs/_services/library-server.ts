import 'server-only';

import type { SkillSummary } from '@keelgate/shared/api';
import type { Loaded } from '@keelgate/server/load-failure';
import { fetchPlugins, fetchSkills } from '@keelgate/server/skills-client';
import type { BundleRow, LibraryBrowse, LibraryFailure, LibraryPage } from '../_types';
import { libraryItems, libraryPage } from '../_utils/library';
import { failure, loadBundles } from './skills-server';

/** The most skills that skills-service answers at once. */
const MOST_AT_ONCE = 100;

/** Every skill that matches, and the sources that were left out because they could not be read. */
async function everySkill(accessToken: string, search: string) {
  const at = (offset: number) =>
    fetchSkills(accessToken, { marketplace: '', keys: [], search, offset, limit: MOST_AT_ONCE });
  const first = await at(0);
  const offsets = [];
  for (let next = MOST_AT_ONCE; next < first.total; next += MOST_AT_ONCE) offsets.push(next);
  const rest = await Promise.all(offsets.map(at));
  const skills: SkillSummary[] = [first, ...rest].flatMap((page) => page.skills);
  return { skills, failures: first.failures ?? [] };
}

const UNKNOWN_USE = 'It cannot be said now which agents have what. Try again, or clear the filter.';
const UNKNOWN_FAVOURITES = 'Your favourites could not be read. Try again, or clear the filter.';

/**
 * One page of the library. skills-service pages its skills and lists its plugins whole, each on its
 * own, so both are read whole here and put into one order: only then are the totals, the numbers of
 * the filters and the pages right. The bundles say who has what in the same pass, without a request
 * for each row. A part that cannot be read is named and the rest still shows. `favourites` is null
 * when they could not be read.
 */
export async function loadLibrary(
  accessToken: string,
  browse: LibraryBrowse,
  favourites: readonly string[] | null,
  bundles: Promise<Loaded<BundleRow[]>> = loadBundles(accessToken),
): Promise<Loaded<LibraryPage>> {
  if (!favourites && browse.show === 'favourites') {
    return { ok: false, status: 503, message: UNKNOWN_FAVOURITES };
  }
  const [skills, plugins, holders] = await Promise.all([
    everySkill(accessToken, browse.search).then(
      (data) => ({ ok: true as const, data }),
      (err: unknown) => failure('[loadLibrary]', err, 'the skills'),
    ),
    fetchPlugins(accessToken, { search: browse.search }).then(
      (data) => ({ ok: true as const, data: data.plugins }),
      (err: unknown) => failure('[loadLibrary]', err, 'the plugins'),
    ),
    bundles,
  ]);
  if (!skills.ok && !plugins.ok) return skills;

  const usageKnown = holders.ok && holders.data.every((b) => b.agents);
  if (!usageKnown && (browse.show === 'used' || browse.show === 'unused')) {
    return { ok: false, status: 503, message: UNKNOWN_USE };
  }
  const failures: LibraryFailure[] = [
    ...(skills.ok
      ? skills.data.failures.map(({ marketplace, message }) => ({
          kind: 'skill' as const,
          source: marketplace,
          message,
        }))
      : [{ kind: 'skill' as const, message: skills.message }]),
    ...(plugins.ok ? [] : [{ kind: 'plugin' as const, message: plugins.message }]),
    ...(holders.ok ? [] : [{ kind: 'bundle' as const, message: holders.message }]),
  ];
  const items = libraryItems(
    skills.ok ? skills.data.skills : [],
    plugins.ok ? plugins.data : [],
    holders.ok ? holders.data : null,
  );
  return {
    ok: true,
    data: { ...libraryPage(items, browse, favourites ?? []), usageKnown, failures },
  };
}
