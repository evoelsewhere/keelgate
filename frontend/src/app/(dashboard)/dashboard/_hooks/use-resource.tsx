'use client';

/**
 * @tier 3 — dashboard-scoped. The store the widgets read through, and one URL of it. What is shown
 * is read again every half minute while the tab is visible, and when the person comes back to it.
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
import { ResourceStore, type Resource } from '../_lib/resource-store';

const REFRESH_MS = 30_000;
const LOADING: Resource<never> = { status: 'loading' };

const StoreContext = createContext<ResourceStore | null>(null);

export function ResourceProvider({ children }: { children: ReactNode }) {
  const [store] = useState(() => new ResourceStore());
  useEffect(() => {
    let last = Date.now();
    const refresh = () => {
      if (document.visibilityState !== 'visible' || Date.now() - last < REFRESH_MS) return;
      last = Date.now();
      store.refresh();
    };
    const timer = window.setInterval(refresh, REFRESH_MS);
    document.addEventListener('visibilitychange', refresh);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener('visibilitychange', refresh);
    };
  }, [store]);
  return <StoreContext value={store}>{children}</StoreContext>;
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
