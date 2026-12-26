/** @tier 3 — catalogs-scoped. The library as the server answers it for the sample skills, plugins and bundles. */

import type { SkillSourceSummary } from '@keelgate/shared/api';
import type { InitialLibrary } from '../_hooks/use-library';
import {
  WHOLE_LIBRARY,
  toBrowse,
  type BundleRow,
  type LibraryBrowse,
  type LibraryFailure,
  type LibraryPage,
} from '../_types';
import { libraryItems, libraryPage } from '../_utils/library';
import { BUNDLE_FIXTURES } from './bundle-story-fixtures';
import { BUNDLE_PLUGIN, PLUGIN_SUMMARIES } from './plugin-story-fixtures';
import { MARKETPLACE_FIXTURES, SKILL_FIXTURES } from './skills-story-fixtures';
import { sourceSummary } from './source-story-fixtures';

/** The sample bundles, the first with a whole plugin too. */
export const LIBRARY_BUNDLES: BundleRow[] = BUNDLE_FIXTURES.map((bundle, i) =>
  i === 0 ? { ...bundle, plugins: [BUNDLE_PLUGIN] } : bundle,
);

/** The sources of the sample skills and plugins, one with a newer version, and the uploads. */
export const LIBRARY_SOURCES: SkillSourceSummary[] = [
  ...MARKETPLACE_FIXTURES.map(({ slug, name, repository, origin, skillCount }) =>
    sourceSummary({ slug, name, repository, origin, skillCount }),
  ),
  sourceSummary({
    slug: 'official',
    name: 'claude-plugins-official',
    repository: 'anthropics/claude-plugins-official',
    updateAvailable: true,
  }),
  sourceSummary({ slug: 'openai', name: 'codex-plugins', repository: 'openai/plugins' }),
  sourceSummary({ slug: 'cursor', name: 'cursor-plugins', repository: 'cursor/plugins' }),
  sourceSummary({
    slug: 'uploads',
    name: 'Uploads',
    kind: 'upload',
    repository: undefined,
    skillCount: 0,
  }),
];

interface Parts {
  bundles?: BundleRow[] | null;
  favourites?: string[];
  failures?: LibraryFailure[];
}

/** One page of the library, made as the server makes it. The search looks at titles and descriptions. */
export function answerLibrary(
  browse: LibraryBrowse,
  { bundles = LIBRARY_BUNDLES, favourites = [], failures = [] }: Parts = {},
): LibraryPage {
  const query = browse.search.toLowerCase();
  const failed = (kind: LibraryFailure['kind'], source: string) =>
    failures.some((f) => f.kind === kind && (f.source ?? source) === source);
  const matches = (item: { name: string; title: string; description: string }) =>
    `${item.title} ${item.name} ${item.description}`.toLowerCase().includes(query);
  const items = libraryItems(
    SKILL_FIXTURES.filter((s) => matches(s) && !failed('skill', s.marketplace)),
    PLUGIN_SUMMARIES.filter((p) => matches(p) && !failed('plugin', p.source)),
    bundles,
  );
  return {
    ...libraryPage(items, browse, favourites),
    usageKnown: !!bundles?.every((b) => b.agents),
    failures,
  };
}

/** What the server renders for an address with these filters. */
export function storyLibrary(browse: Partial<LibraryBrowse> = {}, parts?: Parts): InitialLibrary {
  const full = { ...WHOLE_LIBRARY, ...browse };
  return { browse: full, page: answerLibrary(full, parts), error: null };
}

/** The answer to a request of the BFF. */
export const answerLibraryRequest = (query: URLSearchParams, parts?: Parts) =>
  answerLibrary(toBrowse(Object.fromEntries(query)), parts);
