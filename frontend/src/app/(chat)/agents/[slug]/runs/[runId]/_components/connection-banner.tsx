'use client';

/**
 * @tier 3 — run-page-scoped. Inline banner that surfaces SSE connection issues
 * so the user knows when the stream is degraded or terminally closed and can
 * manually retry. Renders nothing when the connection is healthy, or when it is back before
 * the reader would notice.
 */

import { useEffect, useState } from 'react';
import { Button, Stack, Text } from '@keelgate/hades';
import { useRunContext } from '../_context/run-context';

/**
 * How long a reconnect stays quiet. The platform ends streams as part of its normal work, and a
 * browser waits about three seconds before it opens the next one.
 */
export const RECONNECT_QUIET_MS = 6000;

export function ConnectionBanner() {
  const { connectionStatus } = useRunContext();
  if (connectionStatus === 'closed') return <Banner isClosed />;
  return connectionStatus === 'reconnecting' ? <LateBanner /> : null;
}

/** Mounted for one reconnect, so each one gets its own wait. */
function LateBanner() {
  const [late, setLate] = useState(false);
  useEffect(() => {
    const timer = setTimeout(() => setLate(true), RECONNECT_QUIET_MS);
    return () => clearTimeout(timer);
  }, []);
  return late ? <Banner isClosed={false} /> : null;
}

function Banner({ isClosed }: { isClosed: boolean }) {
  const { reconnect } = useRunContext();
  const message = isClosed
    ? 'Connection lost. The agent may still be running. Reconnect to resume the stream.'
    : 'Reconnecting to the agent stream…';

  return (
    <Stack
      direction="horizontal"
      align="center"
      justify="between"
      gap="cozy"
      shrink
      style={{
        padding: '6px 14px',
        background: isClosed
          ? 'color-mix(in oklch, var(--color-status-error) 18%, transparent)'
          : 'color-mix(in oklch, var(--color-status-degraded) 18%, transparent)',
        borderBottom: '1px solid var(--color-border-subtle)',
      }}
      role="status"
      aria-live="polite"
    >
      <Text as="span" size="caption" color="foreground">
        {message}
      </Text>
      {isClosed && (
        <Button variant="outline" size="sm" onClick={reconnect}>
          Reconnect
        </Button>
      )}
    </Stack>
  );
}
