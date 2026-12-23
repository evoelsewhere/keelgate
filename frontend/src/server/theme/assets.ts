/** The stored files of the theme, as identity keeps them. */
import 'server-only';

import { config } from '@keelgate/server/config';

const TIMEOUT_MS = 10_000;

const address = (name: string) => `${config.keelgateApiUrl}/identity/theme-assets/${name}`;

/** Identity did not answer with the file. */
export class ThemeAssetError extends Error {
  constructor(readonly status: number) {
    super(`theme asset: status ${status}`);
    this.name = 'ThemeAssetError';
  }
}

/** The bytes of a stored file. `name` has passed `themeAssetType`. */
export async function readThemeAsset(name: string): Promise<ArrayBuffer> {
  const res = await fetch(address(name), {
    cache: 'no-store',
    signal: AbortSignal.timeout(TIMEOUT_MS),
  });
  if (!res.ok) throw new ThemeAssetError(res.status);
  return res.arrayBuffer();
}

/** Whether identity says that it has no such file. */
export async function isThemeAssetGone(name: string): Promise<boolean> {
  const res = await fetch(address(name), {
    method: 'HEAD',
    cache: 'no-store',
    signal: AbortSignal.timeout(TIMEOUT_MS),
  });
  return res.status === 404;
}
