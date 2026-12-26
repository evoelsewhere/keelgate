/** @tier 3 — chat-scoped. The frame of the chat and run pages: the whole viewport, under the line that says that runs are paused. */

import type { CSSProperties } from 'react';
import { Stack } from '@keelgate/hades';
import { PermissionsProvider } from '@keelgate/app/(dashboard)/_components/permissions-provider';
import { RunPauseLine } from '@keelgate/app/(dashboard)/_components/run-pause-line';

/**
 * The session supplies the viewer's name and scopes. The height is the dynamic viewport's, so the
 * bottom of the page stays in view on a phone whose browser bars come and go, and the page's own
 * panes scroll, not the page.
 */
export function ChatFrame({ children }: { children: React.ReactNode }) {
  return (
    <PermissionsProvider>
      <Stack
        gap="none"
        overflow="hidden"
        minWidth="none"
        style={{ height: '100dvh', background: 'var(--color-background)' }}
      >
        <RunPauseLine />
        {/* The pages take the height that a line above them leaves. */}
        <Stack
          gap="none"
          grow
          minWidth="none"
          style={{ minHeight: 0, '--page-height': '100%' } as CSSProperties}
        >
          {children}
        </Stack>
      </Stack>
    </PermissionsProvider>
  );
}
