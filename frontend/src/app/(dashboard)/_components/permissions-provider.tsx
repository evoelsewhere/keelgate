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
  /** The permissions could not be read, so the empty `scopes` do not say that there are none. */
  unread?: boolean;
  /** Reads the session again now. It is also read again by itself while `unread`. */
  retry?: () => void;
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

const RETRY_MS = { first: 5_000, longest: 60_000 };

/**
 * Fetches the full session (user identity + permissions) from the BFF and
 * provides both to all child components via a single context. This avoids
 * duplicate session fetches from multiple consumers.
 *
 * When the permissions cannot be read, it tries again by itself. Until then nothing is allowed on a
 * first read, and a later one leaves what is known.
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
  const retry = useCallback(() => {
    setValue((prev) => ({ ...prev, loaded: false, unread: false }));
    refresh();
  }, [refresh]);

  useEffect(() => {
    let timer: ReturnType<typeof setTimeout> | null = null;
    let mounted = true;
    let retryMs = RETRY_MS.first;

    async function loadSession() {
      // A 401 is an answer: there is no session.
      const { data, failed } = await fetch(ApiRoute.session.GET())
        .then(async (res) => ({
          data: res.ok ? await res.json() : null,
          failed: !res.ok && res.status !== 401,
        }))
        .catch(() => ({ data: null, failed: true }));

      if (!mounted) return;

      const unread = failed || data?.permissions?.unread === true;
      const read: SessionContextValue = {
        scopes: data?.permissions?.scopes ?? [],
        user: data?.user ?? null,
        loaded: true,
        unread,
        apiAuthoring: data?.apiAuthoring,
        tenants: data?.tenants ?? [],
        tenantId: data?.tenantId,
      };
      setValue((prev) => (unread && stillHolds(prev, data) ? prev : read));

      if (unread) {
        timer = setTimeout(loadSession, retryMs);
        retryMs = Math.min(retryMs * 2, RETRY_MS.longest);
        return;
      }
      retryMs = RETRY_MS.first;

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

    void loadSession();

    return () => {
      mounted = false;
      if (timer) clearTimeout(timer);
    };
  }, [reads]);

  const session = useMemo(() => ({ ...value, retry, refresh }), [value, retry, refresh]);
  return <SessionContext.Provider value={session}>{children}</SessionContext.Provider>;
}

/** Whether permissions that were read are still those of the session that answers, if one does. */
function stillHolds(
  known: SessionContextValue,
  data: { user?: SessionUser; tenantId?: string } | null,
): boolean {
  if (!known.loaded || known.unread || !known.user) return false;
  return !data || (data.user?.sub === known.user.sub && data.tenantId === known.tenantId);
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
