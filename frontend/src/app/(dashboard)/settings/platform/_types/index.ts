/** The shapes of the platform settings, as the BFF answers them. */

export type SettingSource = 'default' | 'console' | 'file';

export interface EnvironmentSize {
  cpu: string;
  memory: string;
  disk: string;
}

export interface EnvironmentSizes {
  default: EnvironmentSize;
  max: EnvironmentSize;
}

interface SettingOf<K extends string, V> {
  key: K;
  value: V;
  default: V;
  source: SettingSource;
  version: number;
  updated_by?: string;
  updated_at?: string;
  /** The BFF's name for `updated_by`, when it is a person of this organization. */
  updated_by_name?: string;
}

export type ProductNameSetting = SettingOf<'product_name', string>;
export type ThemeSetting = SettingOf<'theme', string | null>;
export type RetentionSetting = SettingOf<'event_retention_days', number>;
export type SizesSetting = SettingOf<'environment_sizes', EnvironmentSizes>;
/** The catalogue entries turned off, and those whose terms were accepted. */
export type DisabledSoftwareSetting = SettingOf<'disabled_software', string[]>;
export type AcceptedTermsSetting = SettingOf<'accepted_terms', string[]>;
export type PlatformSetting =
  | ProductNameSetting
  | ThemeSetting
  | RetentionSetting
  | SizesSetting
  | DisabledSoftwareSetting
  | AcceptedTermsSetting;
export type SettingKey = PlatformSetting['key'];

export interface ThemeFault {
  path: string;
  message: string;
}

export interface PlatformSettingsView {
  settings: PlatformSetting[];
  /** A theme file is mounted on the console, which wins over a saved theme. */
  theme_file: boolean;
  /** Why the saved theme is not in use. Empty when it is, or when none is saved. */
  theme_errors: ThemeFault[];
  /** The release of this console, or null for a development build. */
  release: string | null;
}

export type ThemeCheckResult =
  | {
      ok: true;
      css: string;
      product_name: string | null;
      logo: { dark: string; light: string };
      /** Contrast below its minimum, and a brand only partly set. Neither stops the theme. */
      warnings: ThemeFault[];
      /** Entries this release does not know. */
      ignored: string[];
    }
  | { ok: false; errors: ThemeFault[] };
