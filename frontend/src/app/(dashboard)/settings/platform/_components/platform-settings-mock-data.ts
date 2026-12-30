/** Mock answers of the platform settings BFF, for stories and tests. */
import type { RunPause } from '@keelgate/shared/api';
import type { PlatformSetting, PlatformSettingsView, SettingKey } from '../_types';

export const THEME_DOCUMENT = `keelgateVersion: "1.0.0"
productName: Northwind Agents
tokens:
  --hades-raw-accent-400:
    dark: "#3fb8a0"
    light: "#0b7a66"
`;

/** A theme with a yellow that reads on dark and not on light. */
export const PALE_THEME = `keelgateVersion: "1.0.0"
tokens:
  --hades-raw-accent-400:
    dark: "#ffd400"
    light: "#ffd400"
`;

/** A theme with a value that is no colour, a slot that names no SVG and a key nobody knows. */
export const WRONG_THEME = `keelgateVersion: "1.0.0"
# our colours
tokens:
  --hades-raw-accent-400:
    dark: teal
slots:
  logo:
    dark: https://assets.example.com/logo.png
fonts: none
`;

/** `CHANGED_SETTINGS` with another theme saved. */
export const withTheme = (value: string): PlatformSetting[] =>
  CHANGED_SETTINGS.map((s) => (s.key === 'theme' ? { ...s, value } : s));

const SIZE = { cpu: '2', memory: '4Gi', disk: '10Gi' };
const SIZES = { default: SIZE, max: SIZE };

export const DEFAULT_SETTINGS: PlatformSetting[] = [
  {
    key: 'product_name',
    value: 'Keelgate',
    default: 'Keelgate',
    source: 'default',
    version: 0,
  },
  { key: 'theme', value: null, default: null, source: 'default', version: 0 },
  { key: 'event_retention_days', value: 30, default: 30, source: 'default', version: 0 },
  { key: 'run_record_days', value: 0, default: 0, source: 'default', version: 0 },
  { key: 'environment_sizes', value: SIZES, default: SIZES, source: 'default', version: 0 },
  { key: 'disabled_software', value: [], default: [], source: 'default', version: 0 },
  { key: 'accepted_terms', value: [], default: [], source: 'default', version: 0 },
];

const CHANGED = {
  updated_by: 'usr_1',
  updated_by_name: 'Dana Operator',
  updated_at: '2026-12-20T09:30:00Z',
};

export const CHANGED_SETTINGS: PlatformSetting[] = [
  {
    key: 'product_name',
    value: 'Northwind Agents',
    default: 'Keelgate',
    source: 'console',
    version: 2,
    ...CHANGED,
  },
  {
    key: 'theme',
    value: THEME_DOCUMENT,
    default: null,
    source: 'console',
    version: 1,
    ...CHANGED,
  },
  {
    key: 'event_retention_days',
    value: 90,
    default: 30,
    source: 'console',
    version: 3,
    ...CHANGED,
  },
  {
    key: 'run_record_days',
    value: 180,
    default: 0,
    source: 'console',
    version: 1,
    ...CHANGED,
  },
  {
    key: 'environment_sizes',
    value: { default: SIZE, max: { cpu: '8', memory: '16Gi', disk: '50Gi' } },
    default: SIZES,
    source: 'console',
    version: 1,
    ...CHANGED,
  },
  {
    key: 'disabled_software',
    value: ['mongodb'],
    default: [],
    source: 'console',
    version: 1,
    ...CHANGED,
  },
  {
    key: 'accepted_terms',
    value: [],
    default: [],
    source: 'default',
    version: 0,
  },
];

export const view = (
  settings: PlatformSetting[] = DEFAULT_SETTINGS,
  more: Partial<PlatformSettingsView> = {},
): PlatformSettingsView => ({
  settings,
  theme_file: false,
  theme_errors: [],
  release: '1.0.0',
  last_backup: null,
  ...more,
});

/** `settings` with one of them taken from a file. */
export const fromFile = (key: SettingKey, settings = CHANGED_SETTINGS): PlatformSetting[] =>
  settings.map((s) => (s.key === key ? { ...s, source: 'file' as const } : s));

/** New runs are not paused, and three are at work. */
export const NO_PAUSE: RunPause = { paused: false, runs_at_work: 3 };

export const PAUSED: RunPause = {
  paused: true,
  reason: 'Deployment of version 1.4',
  started_at: new Date(Date.now() - 10 * 60_000).toISOString(),
  ends_at: new Date(Date.now() + 50 * 60_000).toISOString(),
  runs_at_work: 2,
};
