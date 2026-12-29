'use client';

/**
 * @tier 2 — App-level shared layout (no keelgate domain knowledge). Used by: agents, events.
 *
 * A row of controls that may be wider than its container, such as a segmented control with nine
 * options on a phone. It scrolls sideways inside its own box, so the page never does, and fades the
 * end that has controls beyond it.
 *
 * @promote-to-tier-1 if: a surface outside the dashboard needs it; Hades candidate, which needs
 * human approval before any Hades change.
 */
import { useEffect, useRef, type ReactNode } from 'react';
import { Stack } from '@keelgate/hades';

/** How wide an end of the row fades, as the tab strip of Hades does. */
const FADE_PX = 24;

/** Fades each end of the row that has controls beyond it. */
function fadeEnds(row: HTMLElement) {
  const before = row.scrollLeft > 1;
  const after = row.scrollLeft + row.clientWidth < row.scrollWidth - 1;
  const start = before ? `transparent, black ${FADE_PX}px` : 'black';
  const end = after ? `black calc(100% - ${FADE_PX}px), transparent` : 'black';
  row.style.maskImage = before || after ? `linear-gradient(to right, ${start}, ${end})` : '';
}

export function ScrollRow({ children }: { children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null);
  // Counts arrive and the window narrows, so sizes are watched besides the scrolling.
  useEffect(() => {
    const row = ref.current;
    if (!row) return;
    const fade = () => fadeEnds(row);
    const sizes = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(fade);
    [row, ...row.children].forEach((el) => sizes?.observe(el));
    fade();
    row.addEventListener('scroll', fade, { passive: true });
    return () => {
      row.removeEventListener('scroll', fade);
      sizes?.disconnect();
    };
  }, []);

  return (
    <Stack ref={ref} overflow="auto" minWidth="none" maxWidth="full" data-slot="scroll-row">
      {children}
    </Stack>
  );
}
