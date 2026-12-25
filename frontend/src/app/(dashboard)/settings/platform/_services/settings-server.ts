/** The platform settings as identity and the theme loader know them. Server side only. */
import 'server-only';

import { ApiError, keelgateClient } from '@keelgate/server/client';
import { config } from '@keelgate/server/config';
import { segment } from '@keelgate/server/path-segment';
import { resolveUserDisplayNames } from '@keelgate/server/services/identity-server';
import {
  checkThemeDocument,
  forgetAppearance,
  getEffectiveTheme,
  getTheme,
} from '@keelgate/server/theme';
import { isThemeAssetGone } from '@keelgate/server/theme/assets';
import { THEME_ASSET_PATH, themeAssetName } from '@keelgate/lib/theme-assets';
import type {
  PlatformSetting,
  PlatformSettingsView,
  StoredFile,
  ThemeFault,
  ThemeSetting,
  ThemeValues,
} from '../_types';

const UPLOAD_TIMEOUT_MS = 30_000;

const path = (key?: string) =>
  `/identity/platform-settings${key === undefined ? '' : `/${segment(key)}`}`;

const auth = (accessToken: string) => ({ Authorization: `Bearer ${accessToken}` });

function answer<T>(value: T | undefined): T {
  if (value === undefined) throw new ApiError(502, 'UPSTREAM_ERROR', 'empty settings response');
  return value;
}

export async function loadPlatformSettings(accessToken: string): Promise<PlatformSettingsView> {
  const data = answer(
    await keelgateClient.get<{
      settings: PlatformSetting[];
      /** Absent from an identity service of an earlier release. */
      last_backup?: PlatformSettingsView['last_backup'];
    }>(path(), auth(accessToken)),
  );
  const names = await resolveUserDisplayNames(
    accessToken,
    data.settings.map((s) => s.updated_by ?? ''),
  );
  const theme = data.settings.find((s): s is ThemeSetting => s.key === 'theme');
  const mounted = await getTheme();
  let themeErrors: ThemeFault[] = [];
  if (theme?.value) {
    const checked = await checkThemeDocument(theme.value);
    if (!checked.ok) themeErrors = [...checked.errors];
  }
  return {
    settings: data.settings.map((s) => {
      const name = s.updated_by ? names.get(s.updated_by) : undefined;
      return name ? { ...s, updated_by_name: name } : s;
    }),
    theme_file: mounted.theme !== null,
    theme_errors: themeErrors,
    release: mounted.keelgateVersion,
    last_backup: data.last_backup ?? null,
  };
}

/** What stops a theme from being saved: its faults, or files of this console that are gone. */
export async function themeFaults(text: string, origin: string): Promise<ThemeFault[]> {
  const checked = await checkThemeDocument(text);
  if (!checked.ok) return [...checked.errors];
  const slots = Object.entries(checked.loaded.theme?.slots ?? {}).flatMap(([slot, value]) =>
    value.kind === 'font'
      ? [{ path: `slots.${slot}`, url: value.url }]
      : Object.entries(value.urls).map(([mode, url]) => ({ path: `slots.${slot}.${mode}`, url })),
  );
  const gone = await Promise.all(
    slots.map(async ({ path: at, url }) => {
      const name = themeAssetName(url, origin);
      if (name === null || !(await isThemeAssetGone(name))) return [];
      return [{ path: at, message: 'this uploaded file is no longer stored; upload it again' }];
    }),
  );
  return gone.flat();
}

/** The theme the console is drawn with, wherever it comes from. */
export async function themeInUse(): Promise<ThemeValues> {
  const { theme } = await getEffectiveTheme();
  if (!theme) return { tokens: {}, logo: {}, favicon: {} };
  const image = (slot: string) => {
    const value = theme.slots[slot];
    return value?.kind === 'image' ? value.urls : {};
  };
  const font = (slot: string) => {
    const value = theme.slots[slot];
    return value?.kind === 'font' ? value.url : undefined;
  };
  const [fontSans, fontMono] = [font('font.sans'), font('font.mono')];
  return {
    tokens: theme.tokens,
    logo: image('logo'),
    favicon: image('favicon'),
    ...(theme.productName !== undefined && { productName: theme.productName }),
    ...(fontSans !== undefined && { fontSans }),
    ...(fontMono !== undefined && { fontMono }),
  };
}

/** Stores a file for the theme and returns the address the theme can name it by. */
export async function uploadThemeAsset(
  accessToken: string,
  file: Uint8Array<ArrayBuffer>,
  origin: string,
): Promise<StoredFile> {
  if ((await getTheme()).theme) {
    throw new ApiError(
      409,
      'managed_by_file',
      'A theme file is mounted on the console, so nothing is uploaded here.',
    );
  }
  if (!origin.startsWith('https://')) {
    throw new ApiError(
      409,
      'https_required',
      'A theme names files by https:// addresses, and this console has none. Open it over https, or give an address.',
    );
  }
  const res = await fetch(`${config.keelgateApiUrl}${path('theme-assets')}`, {
    method: 'POST',
    headers: { ...auth(accessToken), 'Content-Type': 'application/octet-stream' },
    body: file,
    cache: 'no-store',
    signal: AbortSignal.timeout(UPLOAD_TIMEOUT_MS),
  });
  const body = (await res.json().catch(() => ({}))) as {
    name?: string;
    size?: number;
    code?: string;
    message?: string;
  };
  if (!res.ok) {
    throw new ApiError(res.status, body.code ?? 'UNKNOWN', body.message ?? res.statusText);
  }
  const name = answer(body.name);
  return { url: `${origin}${THEME_ASSET_PATH}/${name}`, name, size: body.size ?? file.byteLength };
}

export async function savePlatformSetting(
  accessToken: string,
  key: string,
  body: unknown,
): Promise<PlatformSetting> {
  const saved = await keelgateClient.put<PlatformSetting>(path(key), body, auth(accessToken));
  forgetAppearance();
  return answer(saved);
}

export async function resetPlatformSetting(
  accessToken: string,
  key: string,
): Promise<PlatformSetting> {
  const reset = await keelgateClient.delete<PlatformSetting>(path(key), auth(accessToken));
  forgetAppearance();
  return answer(reset);
}
