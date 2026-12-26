import type {
  AgentFramework,
  AgentTypeState,
  BundleSkill,
  BundleSkillRef,
  Marketplace,
  PluginRef,
  PluginSummary,
  SkillBundle,
  SkillSummary,
} from '@keelgate/shared/api';
import type { UserPreferences } from '../../_preferences/preferences.schema';
import { APP_ROUTES } from '@keelgate/lib/routing';

/** A bundle with the number of agents it is assigned to, or null when the agents could not be read. */
export interface BundleRow extends SkillBundle {
  agentCount: number | null;
  /** The agents it is assigned to, for their marks; absent where only the count was read. */
  agents?: { slug: string; name: string }[] | null;
}

/**
 * An agent a bundle is assigned to. `lastRunAt` is null when it has never run, and undefined when it
 * was not read: past the agents the page shows first, or when the read failed.
 */
export interface BundleAgent {
  name: string;
  slug: string;
  state: AgentTypeState;
  /** The agent's harness, which decides what of a plugin it uses. */
  framework?: AgentFramework;
  lastRunAt?: string | null;
}

/** The items a list of bundles or agents shows before "+N more". */
export const SHOWN_FIRST = 8;

/** Creating, changing and deleting bundles needs this scope; reading them needs only skills:read. */
export const BUNDLES_WRITE_SCOPE = 'skills:bundles:write';

/** Importing, uploading, updating and removing skills needs this scope. */
export const SKILLS_WRITE_SCOPE = 'skills:write';

/** The pages that share the address of the section. */
export type CatalogTab = 'library' | 'bundles';

/** The page an address names: `?tab=bundles`, else the library. */
export const toTab = (tab: unknown): CatalogTab => (tab === 'bundles' ? 'bundles' : 'library');

/** The source that holds a tenant's uploaded skills. */
export const UPLOADS_SLUG = 'uploads';

/** A Marketplace by its repository. Uploaded skills have none. */
export const marketplaceLabel = (m: { slug: string; repository: string }) =>
  m.repository || (m.slug === UPLOADS_SLUG ? 'Uploads' : m.slug);

/** A bundle declared in git changes only in git. */
export const isDeclared = (bundle: { source: string }) => bundle.source === 'declared';

/** The longest slug skills-service takes: a DNS label. */
export const MAX_BUNDLE_SLUG = 63;

const SLUG_PATTERN = /^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$/;

/** Typed slug text as far as it can be a slug: lowercase letters, digits and hyphens. */
export function slugText(text: string): string {
  return text
    .toLowerCase()
    .replace(/[^a-z0-9-]+/g, '-')
    .slice(0, MAX_BUNDLE_SLUG);
}

/** The slug a name suggests, with no hyphen at either end. */
export function slugFromName(name: string): string {
  return slugText(name.replace(/[^A-Za-z0-9]+/g, '-'))
    .replace(/-+/g, '-')
    .replace(/^-|-$/g, '');
}

export const isBundleSlug = (slug: string) => SLUG_PATTERN.test(slug);

/** The refs of a bundle's skills, as a write sends them. */
export const bundleRefs = (skills: BundleSkillRef[]): BundleSkillRef[] =>
  skills.map(({ marketplace, path }) => ({ marketplace, path }));

export const pluginRefs = (plugins: PluginRef[]): PluginRef[] =>
  plugins.map(({ source, name }) => ({ source, name }));

/** A bundle skill's title, or its folder name while its Marketplace cannot be read. */
export const bundleSkillTitle = (s: BundleSkill) => s.skill?.title ?? s.path.split('/').pop()!;

/** A catalog skill as a bundle skill, at the commit its Marketplace serves. */
export function toBundleSkill(skill: SkillSummary, marketplaces: Marketplace[]): BundleSkill {
  const m = marketplaces.find((x) => x.slug === skill.marketplace);
  return {
    marketplace: skill.marketplace,
    path: skill.path,
    skill,
    repository: m?.repository ?? skill.marketplace,
    ref: m?.ref ?? '',
    commit: m?.commit ?? '',
  };
}

/** The shortest search skills-service applies; the page uses the same rule. */
export const MIN_SEARCH_LENGTH = 3;

/** The skills of the library's page, and of one step of the bundle wizard's picker. */
export const PAGE_SIZE = 10;

/** One page of the skills of every source, as the bundle wizard's picker asks for it. */
export interface SkillsQuery {
  search: string;
  page: number;
}

export type LibraryKind = 'skill' | 'plugin';

/** Which part of the library shows: what agents have, what none has, or the viewer's favourites. */
export type LibraryShow = '' | 'used' | 'unused' | 'favourites';

/** The filters, the search and the page that the library's address holds. Empty is no filter. */
export interface LibraryBrowse {
  kind: LibraryKind | '';
  /** The slug of a source. */
  source: string;
  show: LibraryShow;
  search: string;
  page: number;
}

/** The whole library, from its first page. */
export const WHOLE_LIBRARY: LibraryBrowse = {
  kind: '',
  source: '',
  show: '',
  search: '',
  page: 1,
};

interface ItemBase {
  /** Unique over both kinds. */
  key: string;
  title: string;
  description: string;
  /** The slug of its source. */
  source: string;
  /** The bundles that bring it, a skill also as part of a plugin. Null while they cannot be read. */
  bundles: { slug: string; name: string }[] | null;
  /** The agents that have one of those bundles. Null while they cannot be read. */
  agents: { slug: string; name: string }[] | null;
}

export type LibraryItem = ItemBase &
  ({ kind: 'skill'; skill: SkillSummary } | { kind: 'plugin'; plugin: PluginSummary });

/** What could not be read: a source by its slug, or without one a whole kind. The rest still shows. */
export interface LibraryFailure {
  kind: LibraryKind | 'bundle';
  source?: string;
  message: string;
}

/** One page of the library, with what each filter would show. */
export interface LibraryPage {
  items: LibraryItem[];
  total: number;
  offset: number;
  /** The number of each kind under the other filters. */
  kinds: Record<LibraryKind, number>;
  /** The number of each source, by slug, under the other filters. */
  sources: Record<string, number>;
  /** Whether it is known who uses what, which the filter for it needs. */
  usageKnown: boolean;
  failures: LibraryFailure[];
}

export const EMPTY_LIBRARY: LibraryPage = {
  items: [],
  total: 0,
  offset: 0,
  kinds: { skill: 0, plugin: 0 },
  sources: {},
  usageKnown: false,
  failures: [],
};

/** A failed load. A 502 means the Marketplace is unavailable, and the message says why. */
export interface SkillsLoadError {
  status: number;
  message: string;
  /** Why each refused value of a form was refused, by key. */
  fields?: Record<string, string>;
}

/** The `marketplace:path` key a favourite is stored under. */
export function skillKey(skill: { marketplace: string; path: string }): string {
  return `${skill.marketplace}:${skill.path}`;
}

/** The preferences with one skill added to or removed from the favourites. */
export function toggleFavouriteKey(prev: UserPreferences, key: string): UserPreferences {
  const keys = prev.skills.favouriteSkills;
  const next = keys.includes(key) ? keys.filter((k) => k !== key) : [...keys, key];
  return { ...prev, skills: { favouriteSkills: next } };
}

/** The filters as a query string, for the library's address and the way back to it. */
export function browseQuery(browse: LibraryBrowse, tab: CatalogTab = 'library'): string {
  const query = new URLSearchParams();
  if (tab !== 'library') query.set('tab', tab);
  if (browse.kind) query.set('type', `${browse.kind}s`);
  if (browse.source) query.set('source', browse.source);
  if (browse.show === 'favourites') query.set('favourites', '1');
  else if (browse.show) query.set('used', browse.show === 'used' ? 'yes' : 'no');
  if (browse.search) query.set('search', browse.search);
  if (browse.page > 1) query.set('page', String(browse.page));
  const qs = query.toString();
  return qs ? `?${qs}` : '';
}

export const libraryHref = (browse: LibraryBrowse) =>
  `${APP_ROUTES.catalogs.root}${browseQuery(browse)}`;

/** Whether a filter or the search leaves something out. */
export const isFiltered = ({ kind, source, show, search }: LibraryBrowse) =>
  !!(kind || source || show || search);

/** A skill's page, carrying the filters so that its way back returns to the same results. */
export const skillHref = (skill: { marketplace: string; path: string }, browse: LibraryBrowse) =>
  `${APP_ROUTES.catalogs.skill(skill.marketplace, skill.path)}${browseQuery(browse)}`;

/** The page of a skill or a plugin, with the filters too. */
export const itemHref = (item: LibraryItem, browse: LibraryBrowse) =>
  item.kind === 'skill'
    ? skillHref(item.skill, browse)
    : `${APP_ROUTES.catalogs.plugin(item.plugin.source, item.plugin.name)}${browseQuery(browse)}`;

/** Next hands dynamic params over still percent-encoded. A malformed escape reads as not found. */
export function decodeParam(value: string): string {
  try {
    return decodeURIComponent(value);
  } catch {
    return '';
  }
}

/** The length of a search in code points, as skills-service counts runes. */
export function searchLength(text: string): number {
  return [...text.trim()].length;
}

/** Search text as the API applies it: trimmed, and empty below MIN_SEARCH_LENGTH. */
export function toSearch(text: unknown): string {
  const trimmed = typeof text === 'string' ? text.trim() : '';
  return searchLength(trimmed) < MIN_SEARCH_LENGTH ? '' : trimmed;
}

/** The page number of an address. A missing or invalid one is page 1. */
export function toPage(value: unknown): number {
  const page = Number(value);
  // skills-service rejects an offset past its integer range; no tenant has this many pages.
  const lastPage = 100_000;
  return Number.isInteger(page) && page > 1 ? Math.min(page, lastPage) : 1;
}

type Query = Record<string, unknown>;

/** Reads the filters from an address. A source was called `marketplace` there before. */
export function toBrowse(query: Query): LibraryBrowse {
  const text = (value: unknown) => (typeof value === 'string' ? value : '');
  const used = query.used === 'yes' ? 'used' : query.used === 'no' ? 'unused' : '';
  return {
    kind: query.type === 'skills' ? 'skill' : query.type === 'plugins' ? 'plugin' : '',
    source: text(query.source) || text(query.marketplace),
    show: query.favourites === '1' ? 'favourites' : used,
    search: toSearch(query.search),
    page: toPage(query.page),
  };
}

/** Where the address of a tab that is gone leads now, or null for any other address. */
export function movedTab(query: Query): string | null {
  if (query.tab !== 'plugins' && query.tab !== 'sources') return null;
  const rest = new URLSearchParams();
  if (query.tab === 'plugins') rest.set('type', 'plugins');
  // The dialog that the address opens goes along.
  if (typeof query.add === 'string') rest.set('add', query.add);
  const path = query.tab === 'plugins' ? APP_ROUTES.catalogs.root : APP_ROUTES.catalogs.sources;
  return `${path}${rest.size ? `?${rest}` : ''}`;
}
