'use client';

/**
 * @tier 3 — dashboard-scoped. The store the widgets read through, and one URL of it. What is shown
 * is read again every half minute while the tab is visible, and when the person comes back to it. A
 * hidden tab reads nothing.
 */

import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useState,
  useSyncExternalStore,
  type ReactNode,
} from 'react';
import { ResourceStore, type Freshness, type Resource } from '../_lib/resource-store';

/** How often the page looks for figures that are due. */
const TICK_MS = 5_000;
const LOADING: Resource<never> = { status: 'loading' };

const StoreContext = createContext<ResourceStore | null>(null);

export function ResourceProvider({ children }: { children: ReactNode }) {
  const [store] = useState(() => new ResourceStore());
  useEffect(() => {
    const refresh = () => {
      if (document.visibilityState === 'visible') store.refresh();
    };
    const timer = window.setInterval(refresh, TICK_MS);
    document.addEventListener('visibilitychange', refresh);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener('visibilitychange', refresh);
    };
  }, [store]);
  return <StoreContext value={store}>{children}</StoreContext>;
}

const NOTHING: Freshness = { readAt: null, failing: false };

/** How current the figures on the page are. */
export function useFreshness(): Freshness {
  const store = useContext(StoreContext);
  if (!store) throw new Error('useFreshness must be used inside <ResourceProvider>');
  return useSyncExternalStore(
    useCallback((watcher: () => void) => store.watch(watcher), [store]),
    () => store.freshness(),
    () => NOTHING,
  );
}

/** The JSON at a BFF URL. With a null URL nothing is read, and it stays loading. */
export function useResource<T>(url: string | null): { resource: Resource<T>; retry: () => void } {
  const store = useContext(StoreContext);
  if (!store) throw new Error('useResource must be used inside <ResourceProvider>');
  const subscribe = useCallback(
    (listener: () => void) => (url === null ? () => {} : store.subscribe(url, listener)),
    [store, url],
  );
  const resource = useSyncExternalStore(
    subscribe,
    () => (url === null ? LOADING : store.get(url)),
    () => LOADING,
  ) as Resource<T>;
  const retry = useCallback(() => {
    if (url !== null) store.retry(url);
  }, [store, url]);
  return { resource, retry };
}
