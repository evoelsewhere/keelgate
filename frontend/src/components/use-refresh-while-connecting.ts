'use client';

/** @tier 2 — keelgate-domain-aware: console items. Used by: connections, mcp-gateway, policy. */

import { useEffect, useRef } from 'react';
import { useRouter } from 'next/navigation';

const EVERY_MS = 3_000;
const TIMES = 10;

/**
 * Reads the page's server data again while an item is still being put into
 * service, for half a minute. `waiting` turning on again starts over.
 */
export function useRefreshWhileConnecting(waiting: boolean): void {
  const router = useRouter();
  const read = useRef(router);
  useEffect(() => {
    read.current = router;
  }, [router]);
  useEffect(() => {
    if (!waiting) return;
    let left = TIMES;
    const timer = setInterval(() => {
      read.current.refresh();
      if (--left === 0) clearInterval(timer);
    }, EVERY_MS);
    return () => clearInterval(timer);
  }, [waiting]);
}
