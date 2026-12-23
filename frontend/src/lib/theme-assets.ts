/**
 * The files a person uploads for the theme: a logo, a favicon or a font. Identity stores them and the
 * console serves them under this path, without sign-in. See the white-labelling theme ADR.
 */
export const THEME_ASSET_PATH = '/theme-assets';

/** The limits identity holds a file to. */
export const MAX_SVG_BYTES = 200 * 1024;
export const MAX_FONT_BYTES = 2 * 1024 * 1024;

const NAME = /^[0-9a-f]{64}\.(svg|woff2)$/;

const MEDIA_TYPES: Record<string, string> = { svg: 'image/svg+xml', woff2: 'font/woff2' };

/** The media type of a stored file by its name, or null for a name no stored file can have. */
export function themeAssetType(name: string): string | null {
  const extension = NAME.exec(name)?.[1];
  return extension ? MEDIA_TYPES[extension]! : null;
}

/** The name of the stored file an address on `origin` points at, or null for any other address. */
export function themeAssetName(address: string, origin: string): string | null {
  const prefix = `${origin}${THEME_ASSET_PATH}/`;
  if (!address.startsWith(prefix)) return null;
  const name = address.slice(prefix.length);
  return themeAssetType(name) ? name : null;
}
