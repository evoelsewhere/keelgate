'use client';

/**
 * @tier 2 — App-level shared responsive hook (no keelgate domain knowledge). Used by: model-gateway,
 * triggers, policy, mcp-gateway, integrations.
 *
 * True from the `md` breakpoint (768 px) up, where the sidebar is fixed and a wide table fits. Below
 * it a page swaps its table for stacked `RecordCard` rows. The server snapshot is `false`, so the
 * first paint is the narrow layout and a desktop browser switches once on hydration.
 */
import { useSyncExternalStore } from 'react';

const DESKTOP_QUERY = '(min-width: 768px)';

function subscribe(onChange: () => void): () => void {
  const mq = window.matchMedia(DESKTOP_QUERY);
  mq.addEventListener('change', onChange);
  return () => mq.removeEventListener('change', onChange);
}

const getSnapshot = (): boolean => window.matchMedia(DESKTOP_QUERY).matches;
const getServerSnapshot = (): boolean => false;

export function useIsDesktop(): boolean {
  return useSyncExternalStore(subscribe, getSnapshot, getServerSnapshot);
}
