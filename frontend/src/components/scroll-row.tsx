/**
 * @tier 2 — App-level shared layout (no keelgate domain knowledge). Used by: agents, events.
 *
 * A row of controls that may be wider than its container, such as a segmented control with nine
 * options on a phone. It scrolls sideways inside its own box, so the page never does.
 *
 * @promote-to-tier-1 if: a surface outside the dashboard needs it; Hades candidate, which needs
 * human approval before any Hades change.
 */
import type { ReactNode } from 'react';
import { Stack } from '@keelgate/hades';

export function ScrollRow({ children }: { children: ReactNode }) {
  return (
    <Stack overflow="auto" minWidth="none" maxWidth="full" data-slot="scroll-row">
      {children}
    </Stack>
  );
}
