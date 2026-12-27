'use client';

import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from 'react';

import { hasScopeCovering, hasScopeWithin } from '@keelgate/lib/permissions';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import type { TenantOption } from '@keelgate/server/auth-config';

// ── Types ────────────────────────────────────────────────────────────────────

interface SessionUser {
  sub: string;
  email: string;
  name: string;
}

interface SessionContextValue {
  /** Complete set of scopes the current principal holds. */
  scopes: string[];
  /** Authenticated user identity (email, name, sub). */
  user: SessionUser | null;
  /** Whether the session has been loaded from the BFF. */
  loaded: boolean;
  /** False when the tenant takes its changes from its configuration repository. */
  apiAuthoring?: boolean;
  /** The eligible set from the last sign-in or switch. Empty for older sessions. */
  tenants?: TenantOption[];
  /** The session's tenant; names it when a refused switch left it out of the eligible set. */
  tenantId?: string;
  /** Reads the session again, after something gave the principal other scopes. */
  refresh?: () => void;
}

// ── Context ──────────────────────────────────────────────────────────────────

const SessionContext = createContext<SessionContextValue>({
  scopes: [],
  user: null,
  loaded: false,
});

// ── Provider ─────────────────────────────────────────────────────────────────

/**
 * Fetches the full session (user identity + permissions) from the BFF and
 * provides both to all child components via a single context. This avoids
 * duplicate session fetches from multiple consumers.
 *
 * Renders children immediately — components that depend on session data
 * check `loaded` to handle the async loading window.
 */
export function PermissionsProvider({ children }: { children: ReactNode }) {
  const [value, setValue] = useState<SessionContextValue>({
    scopes: [],
    user: null,
    loaded: false,
  });
  const [reads, setReads] = useState(0);
  const refresh = useCallback(() => setReads((n) => n + 1), []);

  useEffect(() => {
    let timer: ReturnType<typeof setTimeout> | null = null;
    let mounted = true;

    async function loadSession() {
      const res = await fetch(ApiRoute.session.GET());
      const data = res.ok ? await res.json() : null;

      if (!mounted) return;

      setValue({
        scopes: data?.permissions?.scopes ?? [],
        user: data?.user ?? null,
        loaded: true,
        apiAuthoring: data?.apiAuthoring,
        tenants: data?.tenants ?? [],
        tenantId: data?.tenantId,
      });

      // Schedule a proactive re-fetch 4 minutes before the token expires so
      // the context stays in sync for long-lived sessions. The middleware
      // refresh window is 5 minutes, so the next navigation will have already
      // triggered a server-side refresh by the time this fires.
      if (data?.expiresAt) {
        const secondsUntilExpiry = data.expiresAt - Math.floor(Date.now() / 1000);
        if (secondsUntilExpiry > 5 * 60) {
          timer = setTimeout(loadSession, (secondsUntilExpiry - 4 * 60) * 1000);
        }
      }
    }

    loadSession().catch(() => {
      if (mounted) setValue({ scopes: [], user: null, loaded: true });
    });

    return () => {
      mounted = false;
      if (timer) clearTimeout(timer);
    };
  }, [reads]);

  const session = useMemo(() => ({ ...value, refresh }), [value, refresh]);
  return <SessionContext.Provider value={session}>{children}</SessionContext.Provider>;
}

/** Supplies a fixed, loaded scope set. For tests and stories, where no BFF session exists. */
export function StaticPermissionsProvider({
  scopes,
  apiAuthoring,
  refresh,
  children,
}: {
  scopes: string[];
  apiAuthoring?: boolean;
  refresh?: () => void;
  children: ReactNode;
}) {
  return (
    <SessionContext.Provider value={{ scopes, user: null, loaded: true, apiAuthoring, refresh }}>
      {children}
    </SessionContext.Provider>
  );
}

// ── Hooks ────────────────────────────────────────────────────────────────────

/** Returns the current principal's permission set and user identity. */
export function useSession(): SessionContextValue {
  return useContext(SessionContext);
}

/** Returns only the permission scopes and loaded state. */
export function usePermissions(): { scopes: string[]; loaded: boolean } {
  const { scopes, loaded } = useContext(SessionContext);
  return { scopes, loaded };
}

/**
 * Returns whether the caller holds a scope covering `required`. False until the
 * session loads, so a write control never flashes for a caller who lacks it.
 */
export function useHasScope(required: string): boolean {
  const { scopes, loaded } = useContext(SessionContext);
  return loaded && hasScopeCovering(scopes, required);
}

/**
 * As `useHasScope`, and also true for a scope below `required`, such as `triggers:agents:coder:read` below `triggers:read`.
 * For a list that the API narrows to what the caller may see.
 */
export function useHasScopeWithin(required: string): boolean {
  const { scopes, loaded } = useContext(SessionContext);
  return loaded && hasScopeWithin(scopes, required);
}

/**
 * Returns whether the tenant takes its changes from its configuration
 * repository. Agents, environments, triggers, trigger sources and roles are
 * then read-only. False until the session loads.
 */
export function useTenantLocked(): boolean {
  const { apiAuthoring, loaded } = useContext(SessionContext);
  return loaded && apiAuthoring === false;
}
