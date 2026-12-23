import type {
  PATAttributionEntry,
  PATGrantAttribution,
} from '../../model-gateway/_services/tokens-server';
import { agentNameFromPrincipalId } from '@keelgate/utils';
import type { Grant } from '../_types';

export interface GrantIdentity {
  primary: string; // display name for HUMAN, agent name for AGENT, else the principal ID
  email?: string; // email for HUMAN
  ownerName?: string; // PAT owner display name
  ownerEmail?: string; // PAT owner email
  rawId?: string; // principal_id, shown when primary is a resolved name
}

/** The trigger source behind a `trigger-source:<id>` principal. */
export interface GrantSource {
  name: string;
  /** The Integration that owns the source. */
  integration?: string;
}

/** The prefix of a webhook source's principal id. */
export const SOURCE_PRINCIPAL_PREFIX = 'trigger-source:';

export function resolveGrantIdentity(
  grant: Grant,
  patAttribution: Record<string, PATGrantAttribution>,
  userAttribution: Record<string, PATAttributionEntry>,
  sources: Record<string, GrantSource> = {},
): GrantIdentity {
  if (grant.principal_type === 'SERVICE') {
    const source = sources[grant.principal_id];
    if (source) return { primary: source.name, rawId: grant.principal_id };
  }
  if (grant.principal_type === 'HUMAN') {
    const u = userAttribution[grant.principal_id];
    if (u) {
      return {
        primary: u.display_name || u.email,
        email: u.display_name ? u.email || undefined : undefined,
        rawId: grant.principal_id,
      };
    }
    return { primary: grant.principal_id };
  }
  if (grant.principal_type === 'PAT') {
    const pat = patAttribution[grant.principal_id];
    const owner = pat?.owner;
    return {
      primary: pat?.pat_name ?? grant.principal_id,
      ownerName: owner ? owner.display_name || owner.email : undefined,
      ownerEmail: owner?.display_name ? owner.email : undefined,
      rawId: grant.principal_id,
    };
  }
  if (grant.principal_type === 'AGENT') {
    const name = agentNameFromPrincipalId(grant.principal_id);
    if (name) return { primary: name, rawId: grant.principal_id };
  }
  return { primary: grant.principal_id };
}

/**
 * What a list calls a grant's principal, and the line under it. A trigger the page cannot name reads
 * "Trigger 5c0e9a14"; its whole id is for the tooltip.
 */
export function grantName(
  grant: Pick<Grant, 'principal_type' | 'principal_id'>,
  identity: GrantIdentity,
): { name: string; detail?: string } {
  const unnamed = identity.primary === grant.principal_id;
  const trigger = /^trigger(?:-source)?:(.+)$/.exec(grant.principal_id);
  if (grant.principal_type === 'SERVICE' && unnamed && trigger) {
    return { name: `Trigger ${trigger[1]!.slice(0, 8)}` };
  }
  const detail = identity.email ?? identity.ownerName ?? (unnamed ? undefined : identity.rawId);
  return { name: identity.primary, ...(detail !== undefined && { detail }) };
}
