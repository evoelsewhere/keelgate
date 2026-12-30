'use client';

import type { ReactNode } from 'react';

import { Heading, Stack, Text } from '@keelgate/hades';
import { hasScopeCovering, hasScopeWithin } from '@keelgate/lib/permissions';
import { useSession } from './permissions-provider';

/**
 * Page-level scope guard. While the client session is loading (scope unknown),
 * children render as-is — this avoids blanking the route's server-rendered
 * content and Suspense skeleton before the session resolves. Once loaded, the
 * guard swaps to a Forbidden message if the principal does not hold the
 * required scope.
 *
 * This component is a UX affordance, not an enforcement boundary. Enforcement
 * happens at the API layer: every route behind this guard fetches data under
 * the user's own token, so unauthorized users receive no protected data
 * regardless of what this component renders.
 *
 * `within` names other scopes that open the page, each also when the principal holds only one below it: the API then
 * narrows what the page shows. `open` opens it whatever the scopes are, for a right that the page's own read tells.
 *
 * Designed for use in page layouts where the sidebar hides the nav entry
 * but a direct URL navigation should still be handled gracefully.
 */
export function ScopeGuard({
  scope,
  within,
  open = false,
  children,
}: {
  scope: string;
  within?: string | readonly string[];
  open?: boolean;
  children: ReactNode;
}) {
  const { scopes, loaded, unread } = useSession();

  // Optimistic while the session loads: enforcement lives at the API layer
  // (the server-rendered content behind this guard was fetched under the
  // user's own token), so hiding it here only blanks the page — including
  // the route's loading.tsx skeleton — until the client session fetch
  // resolves. Render children and swap to Forbidden only on a confirmed
  // missing scope, which permissions that could not be read do not tell.
  if (!loaded || unread) return <>{children}</>;

  const opens = open || [within ?? []].flat().some((other) => hasScopeWithin(scopes, other));
  if (!hasScopeCovering(scopes, scope) && !opens) {
    return (
      <Stack direction="vertical" align="center" justify="center" minHeight="full">
        <Heading variant="label" level={1}>
          Forbidden
        </Heading>
        <Text color="subtle">You do not have permission to view this page.</Text>
      </Stack>
    );
  }

  return <>{children}</>;
}
