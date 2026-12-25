'use client';

/**
 * @tier 3 — shell-scoped. The line that says that new runs are paused, until when and why. The
 * dashboard shell and the layout of the chat and run pages draw it, so it stands on every page.
 */

import { useCallback, useEffect, useState } from 'react';
import { Stack, StatusDot, Text } from '@keelgate/hades';
import { atWorkWords, pauseEnd } from '@keelgate/lib/run-pause';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import type { RunPause } from '@keelgate/shared/api';
import { useHasScope, useSession } from './permissions-provider';

const REFRESH_MS = 30_000;
/** Sent by the settings when a person pauses or resumes, so that the line follows at once. */
const CHANGED = 'run-pause-changed';

/** Makes the line on this page read the pause again. */
export const runPauseChanged = () => window.dispatchEvent(new Event(CHANGED));

/**
 * The pause that is on. A read that fails keeps what is known, which has its end. The timer takes the
 * line away at that end, whether or not the server can be asked.
 */
function useRunPause(): RunPause | null {
  const { loaded } = useSession();
  const mayCount = useHasScope('platform:settings:read');
  const [pause, setPause] = useState<RunPause | null>(null);

  const read = useCallback(async () => {
    try {
      const res = await fetch(ApiRoute.runPause.status(mayCount), { cache: 'no-store' });
      if (res.ok) setPause(((await res.json()) as { data: RunPause }).data);
    } catch {
      // Not reached: what is known stays.
    }
  }, [mayCount]);

  useEffect(() => {
    if (!loaded) return;
    const tick = () => {
      if (document.visibilityState === 'visible') void read();
    };
    const first = window.setTimeout(tick, 0);
    const timer = window.setInterval(tick, REFRESH_MS);
    document.addEventListener('visibilitychange', tick);
    window.addEventListener(CHANGED, tick);
    return () => {
      window.clearTimeout(first);
      window.clearInterval(timer);
      document.removeEventListener('visibilitychange', tick);
      window.removeEventListener(CHANGED, tick);
    };
  }, [loaded, read]);

  const endsAt = pause?.paused ? pause.ends_at : undefined;
  useEffect(() => {
    if (!endsAt) return;
    const timer = window.setTimeout(
      () => setPause(null),
      Math.max(0, Date.parse(endsAt) - Date.now()),
    );
    return () => window.clearTimeout(timer);
  }, [endsAt]);

  return endsAt ? pause : null;
}

export function RunPauseLine() {
  const pause = useRunPause();
  if (!pause?.ends_at) return null;
  const why = pause.reason ?? '';
  const words =
    pause.runs_at_work === undefined
      ? why
      : `${why.replace(/\.$/, '')}. ${atWorkWords(pause.runs_at_work)}`;
  return (
    <Stack
      direction="horizontal"
      align="center"
      gap="snug"
      role="status"
      paddingInline="comfortable"
      paddingBlock="snug"
      shrink={false}
      minWidth="none"
      style={{
        background: 'var(--color-surface)',
        borderBottom: '1px solid var(--color-border-subtle)',
      }}
    >
      <StatusDot status="degraded" size="sm" />
      <Stack minWidth="none" style={{ overflowWrap: 'anywhere' }}>
        <Text size="supporting">
          {`New runs are paused until ${pauseEnd(pause.ends_at)}: ${words}`}
        </Text>
      </Stack>
    </Stack>
  );
}
