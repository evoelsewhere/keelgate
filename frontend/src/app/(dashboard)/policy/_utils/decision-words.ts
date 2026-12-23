/**
 * @tier 3 — policy-scoped. A policy decision in words. The check answers with a code such as
 * `role:ml-engineer` or `deny:no_matching_grant`.
 */

import { hasScopeCovering, scopeCovers } from '@keelgate/lib/permissions';
import type { CheckResponse, PrincipalType } from '../_types';

/** As much of a role as a decision needs. */
export interface RoleScopes {
  role: string;
  scopes: string[];
}

const ROLES_NAMED = 5;

/** The roles that give the scope, as "ml-engineer, support and 2 more", or null. */
function holders(scope: string, roles: RoleScopes[]): string | null {
  const names = roles.filter((r) => hasScopeCovering(r.scopes, scope)).map((r) => r.role);
  if (names.length === 0) return null;
  const rest = names.length - ROLES_NAMED;
  return names.slice(0, ROLES_NAMED).join(', ') + (rest > 0 ? ` and ${rest} more` : '');
}

export function decisionWords(
  { allow, reason }: CheckResponse,
  asked: { scope: string; type: PrincipalType; role: string },
  /** The tenant's roles, empty when the page could not read them. */
  roles: RoleScopes[],
): string {
  const [kind = '', ...rest] = reason.split(':');
  const detail = rest.join(':');

  if (allow) {
    if (kind === 'grant') {
      return detail === asked.scope
        ? `A grant holds ${asked.scope}.`
        : `A grant holds ${detail}, which covers ${asked.scope}.`;
    }
    if (kind === 'role') {
      const covers = roles.find((r) => r.role === detail)?.scopes;
      const exact = covers === undefined || covers.includes(asked.scope);
      return exact
        ? `The role ${detail} holds ${asked.scope}.`
        : `The role ${detail} holds a scope that covers ${asked.scope}.`;
    }
    if (kind === 'egress') return `A grant opens the host ${detail}.`;
    if (reason === 'allow:authenticated') return 'Anyone who is signed in may.';
    return reason;
  }

  if (reason === 'deny:tenant_denied')
    return 'Every request of this tenant is refused, because the policy did not build.';
  if (reason === 'deny:delegation_required')
    return 'This principal may only do this while acting for a person.';
  if (reason !== 'deny:no_matching_grant') return reason;

  // Roles apply to people only.
  if (asked.type !== 'HUMAN') return `No grant of this principal holds ${asked.scope}.`;
  const missing = asked.role
    ? `Neither a grant of this person nor the role ${asked.role} holds ${asked.scope}.`
    : `No grant of this person holds ${asked.scope}.`;
  if (roles.length === 0) return missing;
  const names = holders(asked.scope, roles);
  return `${missing} ${names ? `Roles that hold it: ${names}.` : 'No role holds it.'}`;
}

export interface ScopeSource {
  scope: string;
  /** Where the principal has the scope from: "Role ml-engineer, Direct grant". */
  from: string;
}

/** Each effective scope with the roles and grants that list it. */
export function scopeSources(
  effective: string[],
  fromRoles: RoleScopes[],
  fromGrants: { scopes: string[] }[],
): ScopeSource[] {
  return [...effective].sort().map((scope) => {
    const roles = fromRoles.filter((r) => r.scopes.some((s) => scopeCovers(s, scope)));
    const grants = fromGrants.filter((g) => g.scopes.some((s) => scopeCovers(s, scope))).length;
    return {
      scope,
      from: [
        ...roles.map((r) => `Role ${r.role}`),
        ...(grants > 0 ? [grants === 1 ? 'Direct grant' : `${grants} direct grants`] : []),
      ].join(', '),
    };
  });
}
