import 'server-only';
import { cache } from 'react';
import { config } from '@keelgate/server/config';
import { mergeWithDefaults, PREFERENCE_DEFAULTS } from './preferences.schema';
import type { UserPreferences } from './preferences.schema';

/**
 * The user's stored preferences from the identity service, or null when they could not be read, which
 * is not the same as nothing saved. The page waits for this, so it gives up early.
 * Wrapped in React.cache() so multiple RSCs in the same request (layout + page)
 * share a single fetch rather than each issuing their own.
 */
export const readPreferences = cache(
  async (accessToken: string): Promise<UserPreferences | null> => {
    try {
      const res = await fetch(`${config.keelgateApiUrl}/identity/preferences`, {
        headers: { Authorization: `Bearer ${accessToken}` },
        cache: 'no-store',
        signal: AbortSignal.timeout(500),
      });
      const raw: unknown = res.ok ? await res.json() : null;
      return typeof raw === 'object' && raw !== null
        ? mergeWithDefaults(raw as Record<string, unknown>)
        : null;
    } catch {
      return null;
    }
  },
);

/** The same for a page that only shows them: the defaults when they could not be read. */
export const getPreferences = async (accessToken: string): Promise<UserPreferences> =>
  (await readPreferences(accessToken)) ?? PREFERENCE_DEFAULTS;
