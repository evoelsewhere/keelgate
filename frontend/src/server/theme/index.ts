/**
 * The theme a page is drawn with. A `theme.yaml` in the mounted theme directory is read once and held
 * per process, and an invalid one throws, so no page serves. Without one, the theme saved in the
 * console is used, and the default without that too. `KEELGATE_THEME_DIR` overrides the directory for
 * tests.
 */
import 'server-only';

import { stat } from 'node:fs/promises';
import path from 'node:path';
import { headers } from 'next/headers';
import defaults from '@keelgate/hades/defaults.json';
import manifest from '@keelgate/hades/manifest.json';
import {
  fontPreloads,
  generateThemeCss,
  themeHash,
  validateTheme,
  type Theme,
  type ThemeError,
  type ThemeManifest,
  type ThemeReport,
} from '@keelgate/hades/theme';
import { instanceKeelgateVersion } from '@keelgate/lib/keelgate-version';
import { defaultTheme, type IdentityTheme } from '@keelgate/theme/default';
import {
  MAX_THEME_YAML_BYTES,
  ThemeYamlTooLargeError,
  isMissing,
  readThemeDocument,
} from '@keelgate/lib/theme-document';
import { THEME_OVERRIDE_HEADER } from '@keelgate/lib/theme-override';
import { savedAppearance, type Appearance } from './appearance';

export { forgetAppearance } from './appearance';

export const DEFAULT_THEME_DIR = '/etc/keelgate/theme';

// The JSON import widens the manifest's unions to string; the cast restores them.
const hadesManifest = manifest as ThemeManifest;

/** What the process holds after loading: the theme, or the default when there is none. */
export interface LoadedTheme {
  /** The keelgate release of this instance, or null for a non-release build, which skips the version check. */
  readonly keelgateVersion: string | null;
  /** The validated theme, or null when no theme is mounted. */
  readonly theme: Theme | null;
  /** The validator's report; empty when no theme is mounted. */
  readonly report: ThemeReport;
  /** The CSS the root layout inlines; empty when no theme is mounted. */
  readonly css: string;
  /** Resolved URLs of the theme's fonts, one `<link rel="preload">` each. */
  readonly fontPreloads: readonly string[];
  /** The effective brand: the keelgate default overlaid by the theme. */
  readonly brand: IdentityTheme;
}

/** Thrown when the document fails validation. Every fault is in `errors` and in the message. */
export class ThemeLoadError extends Error {
  readonly errors: readonly ThemeError[];

  constructor(dir: string, errors: readonly ThemeError[]) {
    const lines = errors.map((e) => `  ${e.path || '(document)'}: ${e.message}`);
    super(`theme at ${dir} is invalid:\n${lines.join('\n')}`);
    this.name = 'ThemeLoadError';
    this.errors = errors;
  }
}

const EMPTY_REPORT: ThemeReport = {
  ignored: [],
  fallThrough: [],
  mixedIdentity: [],
  versionCheckSkipped: false,
  contrastWarnings: [],
};

/** The directory `theme.yaml` is read from. */
export function themeDir(): string {
  return process.env.KEELGATE_THEME_DIR || DEFAULT_THEME_DIR;
}

async function directoryExists(dir: string): Promise<boolean> {
  try {
    return (await stat(dir)).isDirectory();
  } catch (err) {
    if (isMissing(err)) return false;
    throw err;
  }
}

function brandFromTheme(theme: Theme): IdentityTheme {
  const logo = theme.slots.logo;
  const favicon = theme.slots.favicon;
  const logoUrls = logo?.kind === 'image' ? logo.urls : {};
  const faviconUrls = favicon?.kind === 'image' ? favicon.urls : {};
  const faviconDark = faviconUrls.dark;
  const faviconLight = faviconUrls.light;
  return {
    productName: theme.productName ?? defaultTheme.productName,
    logo: {
      dark: logoUrls.dark ?? defaultTheme.logo.dark,
      light: logoUrls.light ?? defaultTheme.logo.light,
    },
    ...(faviconDark || faviconLight
      ? {
          favicon: {
            ...(faviconDark ? { dark: faviconDark } : {}),
            ...(faviconLight ? { light: faviconLight } : {}),
          },
        }
      : {}),
  };
}

function describeVersion(keelgateVersion: string | null): string {
  return keelgateVersion ? `keelgate ${keelgateVersion}` : 'keelgate development build';
}

function logLoaded(dir: string, loaded: LoadedTheme): void {
  // There is no server-side logger here, so log one line at startup.
  if (!loaded.theme) {
    console.info(
      `[theme] no theme at ${dir}; serving the default (${describeVersion(loaded.keelgateVersion)})`,
    );
    return;
  }
  const { theme, report } = loaded;
  const ignored = report.ignored.map((e) => `${e.kind} ${e.name}`);
  console.info(
    `[theme] loaded theme at ${dir}: ${describeVersion(loaded.keelgateVersion)}, theme written for keelgate ${theme.keelgateVersion}${report.versionCheckSkipped ? ' (not compared: not a release build)' : ''}, hash ${theme.hash}` +
      `; ignored: ${ignored.length ? ignored.join(', ') : 'none'}` +
      `; falls through to the default: ${report.fallThrough.length ? report.fallThrough.join(', ') : 'nothing'}`,
  );
  const mixed = report.mixedIdentity;
  if (mixed.length) {
    console.warn(
      `[theme] the theme at ${dir} mixes its own identity with keelgate defaults; still showing keelgate: ${mixed.join(', ')}`,
    );
  }
  for (const w of report.contrastWarnings) {
    console.warn(`[theme] contrast warning at ${w.path}: ${w.message}`);
  }
}

/** Loads the theme document in `dir`. Exported for tests; the app uses `getTheme()`. */
export async function loadThemeFrom(dir: string): Promise<LoadedTheme> {
  const keelgateVersion = instanceKeelgateVersion();
  let text: string;
  try {
    text = await readThemeDocument(path.join(dir, 'theme.yaml'));
  } catch (err) {
    if (err instanceof ThemeYamlTooLargeError) {
      const error = new ThemeLoadError(dir, [
        { path: 'theme.yaml', message: `theme.yaml ${err.message}` },
      ]);
      console.error(`[theme] ${error.message}`);
      throw error;
    }
    if (!isMissing(err)) throw err;
    // Only an absent directory means no theme. A directory without theme.yaml is a
    // mis-mounted theme, which the default would hide.
    if (await directoryExists(dir)) {
      const error = new ThemeLoadError(dir, [
        { path: 'theme.yaml', message: 'the theme directory exists but has no theme.yaml' },
      ]);
      console.error(`[theme] ${error.message}`);
      throw error;
    }
    const loaded = withoutTheme(keelgateVersion);
    logLoaded(dir, loaded);
    return loaded;
  }

  const result = await check(text);
  if (!result.ok) {
    const error = new ThemeLoadError(dir, result.errors);
    console.error(`[theme] ${error.message}`);
    throw error;
  }

  const loaded = fromResult(keelgateVersion, result.theme, result.report);
  logLoaded(dir, loaded);
  return loaded;
}

function check(text: string) {
  return validateTheme(text, {
    manifest: hadesManifest,
    defaults,
    keelgateVersion: instanceKeelgateVersion(),
  });
}

function fromResult(
  keelgateVersion: string | null,
  theme: Theme,
  report: ThemeReport,
): LoadedTheme {
  return {
    keelgateVersion,
    theme,
    report,
    css: generateThemeCss(theme),
    fontPreloads: fontPreloads(theme),
    brand: brandFromTheme(theme),
  };
}

function withoutTheme(keelgateVersion: string | null): LoadedTheme {
  return {
    keelgateVersion,
    theme: null,
    report: EMPTY_REPORT,
    css: '',
    fontPreloads: [],
    brand: defaultTheme,
  };
}

/** A theme document a person wrote, checked as a mounted one is, with what it would draw. */
export type ThemeCheck =
  | { readonly ok: true; readonly loaded: LoadedTheme }
  | { readonly ok: false; readonly errors: readonly ThemeError[] };

export async function checkThemeDocument(text: string): Promise<ThemeCheck> {
  if (Buffer.byteLength(text, 'utf8') > MAX_THEME_YAML_BYTES) {
    return {
      ok: false,
      errors: [{ path: '', message: `the theme ${new ThemeYamlTooLargeError().message}` }],
    };
  }
  const result = await check(text);
  if (!result.ok) return { ok: false, errors: result.errors };
  return { ok: true, loaded: fromResult(instanceKeelgateVersion(), result.theme, result.report) };
}

let loading: Promise<LoadedTheme> | null = null;

/** The mounted theme, read once per process on first call. Rejects when the document is invalid. */
export function getTheme(): Promise<LoadedTheme> {
  loading ??= loadThemeFrom(themeDir());
  return loading;
}

/** The last saved theme that was checked, by hash: null for one that does not pass. */
let saved: { hash: string; loaded: LoadedTheme | null } | null = null;

async function savedTheme(text: string): Promise<LoadedTheme | null> {
  const hash = await themeHash(text);
  if (saved?.hash === hash) return saved.loaded;
  let loaded: LoadedTheme | null = null;
  try {
    const result = await checkThemeDocument(text);
    if (result.ok) loaded = result.loaded;
    else {
      // A release can tighten the rules after a theme was saved. The console has to stay usable.
      console.error(`[theme] the saved theme is not used: ${result.errors[0]?.message}`);
    }
  } catch (err) {
    console.error(`[theme] the saved theme is not used: ${(err as Error).message}`);
  }
  saved = { hash, loaded };
  return loaded;
}

/** The name saved in the console or set in a file replaces the one of the theme. */
function named(loaded: LoadedTheme, appearance: Appearance | null): LoadedTheme {
  if (!appearance || appearance.product_name_source === 'default') return loaded;
  return { ...loaded, brand: { ...loaded.brand, productName: appearance.product_name } };
}

/** The mounted theme, or without one the saved theme, or the default. */
export async function getEffectiveTheme(): Promise<LoadedTheme> {
  const mounted = await getTheme();
  const appearance = await savedAppearance();
  if (mounted.theme || !appearance?.theme) return named(mounted, appearance);
  return named((await savedTheme(appearance.theme)) ?? mounted, appearance);
}

/**
 * The theme of the page being drawn. `?theme=default` draws it with the default, for this request
 * only, so that a theme that cannot be read can be replaced.
 */
export async function getPageTheme(): Promise<LoadedTheme> {
  if ((await headers()).get(THEME_OVERRIDE_HEADER) !== 'default') return getEffectiveTheme();
  const { keelgateVersion } = await getTheme();
  return named(withoutTheme(keelgateVersion), await savedAppearance());
}

/** The effective brand: the default overlaid by the theme and the saved product name. */
export async function getBrand(): Promise<IdentityTheme> {
  return (await getEffectiveTheme()).brand;
}
