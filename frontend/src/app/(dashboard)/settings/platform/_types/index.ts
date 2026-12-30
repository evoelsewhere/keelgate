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
/** For how many days after its end a run keeps its messages and events; 0 keeps them for good. */
export type RunRecordSetting = SettingOf<'run_record_days', number>;
export type SizesSetting = SettingOf<'environment_sizes', EnvironmentSizes>;
/** The catalogue entries turned off, and those whose terms were accepted. */
export type DisabledSoftwareSetting = SettingOf<'disabled_software', string[]>;
export type AcceptedTermsSetting = SettingOf<'accepted_terms', string[]>;
export type PlatformSetting =
  | ProductNameSetting
  | ThemeSetting
  | RetentionSetting
  | RunRecordSetting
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
  /** Null when no backup was made. `at` is null when the time cannot be read. */
  last_backup: { at: string | null } | null;
}

/** A value for each mode; a mode the theme leaves out is absent. */
export interface ModeValues {
  dark?: string;
  light?: string;
}

/** What a theme sets, by its parts. Everything absent is the default. */
export interface ThemeValues {
  productName?: string;
  tokens: Record<string, ModeValues>;
  logo: ModeValues;
  favicon: ModeValues;
  fontSans?: string;
  fontMono?: string;
}

/** A file that was stored for the theme, with the address a theme names it by. */
export interface StoredFile {
  url: string;
  name: string;
  size: number;
}
