/** The Hades theme module (`@keelgate/hades/theme`): no React, no DOM, no Node built-ins, so it runs anywhere. */
export { validateTheme, type TokenDefaults, type ValidateOptions } from './validate';
export { contrastRatio } from './contrast';
export { toHex, toOklch, type Oklch } from './oklch';
export { generateThemeCss, fontPreloads, DARK_SELECTOR, LIGHT_SELECTOR } from './css';
export { familyNameForSlot, familyTokenForSlot } from './manifest';
export type {
  ThemeManifest,
  ThemeManifestContrast,
  ThemeManifestMapping,
  ThemeManifestSlot,
  ThemeManifestToken,
} from './manifest';
export {
  ASSET_URL_PATTERN,
  KEELGATE_VERSION_PATTERN,
  FORMAT_PATTERNS,
  assetExtensionPattern,
  hasAssetExtension,
  isAssetUrl,
  isKeelgateVersion,
  keelgateMajor,
  matchesFormat,
} from './formats';
export { themeHash } from './hash';
export type {
  ContrastWarning,
  IgnoredEntry,
  Theme,
  ThemeError,
  ThemeReport,
  ThemeSlot,
  ThemeTokenValues,
  ValidationResult,
} from './types';
