import 'server-only';

/**
 * @tier 3 — policy-scoped. Who the principals of some grants are: the names of people, the names and
 * owners of API keys, and the trigger sources. Shared by the overview and the grants page.
 */

import { listSources } from '@keelgate/server/triggers-client';
import { resolveUserDisplayNames } from '@keelgate/server/services/identity-server';
import { fetchPATAttribution } from '../../model-gateway/_services/tokens-server';
import type {
  PATAttributionEntry,
  PATGrantAttribution,
} from '../../model-gateway/_services/tokens-server';
import type { Grant } from '../_types';
import { SOURCE_PRINCIPAL_PREFIX, type GrantSource } from '../_utils/grant-identity';

export interface GrantAttribution {
  patAttribution: Record<string, PATGrantAttribution>;
  userAttribution: Record<string, PATAttributionEntry>;
  sourceAttribution: Record<string, GrantSource>;
}

/**
 * The trigger source behind each `trigger-source:<id>` principal. Reading sources needs
 * triggers:read; without it, or on a failure, those grants show their principal id.
 */
async function loadSources(
  accessToken: string,
  grants: Grant[],
): Promise<Record<string, GrantSource>> {
  const wanted = grants.some(
    (g) => g.principal_type === 'SERVICE' && g.principal_id.startsWith(SOURCE_PRINCIPAL_PREFIX),
  );
  if (!wanted) return {};
  try {
    const sources = await listSources(accessToken);
    return Object.fromEntries(
      sources.map((s) => [
        `${SOURCE_PRINCIPAL_PREFIX}${s.id}`,
        { name: s.name, ...(s.integration && { integration: s.integration }) },
      ]),
    );
  } catch {
    return {};
  }
}

/** Pass the grants a page shows: the lookups by id take at most 100 at a time. */
export async function loadGrantAttribution(
  accessToken: string,
  grants: Grant[],
): Promise<GrantAttribution> {
  const idsOf = (type: Grant['principal_type']) =>
    grants.filter((g) => g.principal_type === type).map((g) => g.principal_id);

  // Names come from the by-id lookup, which needs no directory scope (identity:users:read).
  const [pats, userNames, sourceAttribution] = await Promise.all([
    fetchPATAttribution(accessToken, idsOf('PAT')),
    resolveUserDisplayNames(accessToken, idsOf('HUMAN')),
    loadSources(accessToken, grants),
  ]);

  const userAttribution: Record<string, PATAttributionEntry> = {};
  for (const [id, displayName] of userNames) {
    userAttribution[id] = { id, email: '', display_name: displayName };
  }

  return {
    patAttribution: pats.ok ? pats.attribution : {},
    userAttribution,
    sourceAttribution,
  };
}
