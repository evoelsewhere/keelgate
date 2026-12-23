/** The words for what a setup script did, on the run page and in an environment's results. */

import type { SandboxSetupPayload } from '@keelgate/shared/api';
import { fmtDateTime } from '@keelgate/utils/format';

/** "41 s", "2 min 5 s". */
export function fmtSeconds(seconds: number): string {
  if (seconds < 60) return `${seconds} s`;
  const rest = seconds % 60;
  return rest ? `${Math.floor(seconds / 60)} min ${rest} s` : `${seconds / 60} min`;
}

/** Why a script did not end well. -1 is one that timed out or was cut short. */
export const setupOutcome = (exitCode: number) =>
  exitCode < 0 ? 'Timed out or cut short' : `Failed with exit code ${exitCode}`;

/** The one line a run shows for its setup script. */
export function setupLine(p: SandboxSetupPayload, timeZone?: string): string {
  switch (p.status) {
    case 'ready':
      return `Setup script ran in ${fmtSeconds(p.duration_seconds)}`;
    case 'restored':
      return `Started from the setup result of ${fmtDateTime(p.ran_at, timeZone)}`;
    case 'unsaved':
      return 'Setup script ran, but its result could not be kept';
    case 'failed':
      return p.exit_code < 0
        ? 'Setup script timed out or was cut short'
        : `Setup script failed with exit code ${p.exit_code}`;
  }
}
