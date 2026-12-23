'use client';

/** Watches a new key for its first request, while the tab is visible, for ten minutes. */
import { useEffect, useState } from 'react';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';

export const POLL_MS = 3_000;
export const WATCH_MS = 10 * 60_000;

export type FirstRequest = 'waiting' | 'arrived' | 'stopped';

async function hasRequests(tokenId: string): Promise<boolean> {
  try {
    const res = await fetch(ApiRoute.usageStats.GET(tokenId), { cache: 'no-store' });
    if (!res.ok) return false;
    const body = (await res.json()) as { requests: number };
    return body.requests > 0;
  } catch {
    // The next tick asks again.
    return false;
  }
}

export function useFirstRequest(tokenId: string | null) {
  const [round, setRound] = useState(0);
  const watch = `${tokenId}:${round}`;
  const [ended, setEnded] = useState<{ watch: string; state: FirstRequest } | null>(null);

  useEffect(() => {
    if (tokenId === null) return;
    const deadline = Date.now() + WATCH_MS;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let asking = false;
    let done = false;

    const end = (state: FirstRequest) => {
      done = true;
      setEnded({ watch, state });
    };
    const tick = async () => {
      clearTimeout(timer);
      if (asking || done) return;
      asking = true;
      const arrived = document.visibilityState === 'visible' && (await hasRequests(tokenId));
      asking = false;
      if (done) return;
      if (arrived) end('arrived');
      else if (Date.now() >= deadline) end('stopped');
      else timer = setTimeout(() => void tick(), POLL_MS);
    };
    const onVisible = () => {
      if (document.visibilityState === 'visible') void tick();
    };

    document.addEventListener('visibilitychange', onVisible);
    void tick();
    return () => {
      done = true;
      clearTimeout(timer);
      document.removeEventListener('visibilitychange', onVisible);
    };
  }, [tokenId, watch]);

  const state: FirstRequest = ended?.watch === watch ? ended.state : 'waiting';
  return { state, checkAgain: () => setRound((n) => n + 1) };
}
