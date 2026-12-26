'use client';

/** @tier 3 — run-page-scoped. The edge of a pane beside the run, which a person drags. The width is kept with their preferences. */

import { ResizeHandle } from '@keelgate/hades';
import { usePreferences } from '@keelgate/app/(dashboard)/_preferences/preferences-context';
import {
  RUN_PANE_WIDTH,
  type RunPanesPreferences,
} from '@keelgate/app/(dashboard)/_preferences/preferences.schema';

type Pane = keyof RunPanesPreferences;

export const usePaneWidth = (pane: Pane): number => usePreferences().preferences.runPanes[pane];

export function PaneResize({ pane }: { pane: Pane }) {
  const width = usePaneWidth(pane);
  const { updatePreferences } = usePreferences();
  const { min, max, default: usual } = RUN_PANE_WIDTH[pane];
  return (
    <ResizeHandle
      label={pane === 'runs' ? 'Width of the runs' : 'Width of the details'}
      pane={pane === 'runs' ? 'start' : 'end'}
      value={width}
      min={min}
      max={max}
      defaultValue={usual}
      onChange={(next) =>
        updatePreferences((p) => ({ ...p, runPanes: { ...p.runPanes, [pane]: next } }))
      }
    />
  );
}
