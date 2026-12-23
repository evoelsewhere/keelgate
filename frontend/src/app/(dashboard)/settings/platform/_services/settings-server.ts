/** The platform settings as identity and the theme loader know them. Server side only. */
import 'server-only';

import { ApiError, keelgateClient } from '@keelgate/server/client';
import { segment } from '@keelgate/server/path-segment';
import { resolveUserDisplayNames } from '@keelgate/server/services/identity-server';
import { checkThemeDocument, forgetAppearance, getTheme } from '@keelgate/server/theme';
import type {
  PlatformSetting,
  PlatformSettingsView,
  ThemeCheckResult,
  ThemeFault,
  ThemeSetting,
} from '../_types';

const path = (key?: string) =>
  `/identity/platform-settings${key === undefined ? '' : `/${segment(key)}`}`;

const auth = (accessToken: string) => ({ Authorization: `Bearer ${accessToken}` });

function answer<T>(value: T | undefined): T {
  if (value === undefined) throw new ApiError(502, 'UPSTREAM_ERROR', 'empty settings response');
  return value;
}

export async function loadPlatformSettings(accessToken: string): Promise<PlatformSettingsView> {
  const data = answer(
    await keelgateClient.get<{ settings: PlatformSetting[] }>(path(), auth(accessToken)),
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
  };
}

export async function checkTheme(text: string): Promise<ThemeCheckResult> {
  const checked = await checkThemeDocument(text);
  if (!checked.ok) return { ok: false, errors: [...checked.errors] };
  const { css, report, theme, brand } = checked.loaded;
  return {
    ok: true,
    css,
    product_name: theme?.productName ?? null,
    logo: brand.logo,
    warnings: [
      ...report.contrastWarnings,
      ...report.mixedIdentity.map((name) => ({
        path: name,
        message: 'left to the default, so two brands show',
      })),
    ],
    ignored: report.ignored.map((e) => `${e.kind} ${e.name}`),
  };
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
