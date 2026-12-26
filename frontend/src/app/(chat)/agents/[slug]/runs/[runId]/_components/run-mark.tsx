/** @tier 3 — run-page-scoped. A run's state as the run page's small mark, for rows that list runs. */

import { Icon } from '@keelgate/hades';

/** A spinner while the run works, a clock while it waits, a red cross when it failed, and a check once it is done. */
export function RunMark({
  running,
  waiting,
  failed,
}: {
  running?: boolean;
  waiting?: boolean;
  failed?: boolean;
}) {
  return (
    <Icon
      name={running ? 'loader' : waiting ? 'clock' : failed ? 'circle-x' : 'circle-check'}
      spin={running}
      size="2xs"
      color={running ? 'accent' : failed ? 'status-error' : 'subtle'}
      label={running ? 'Running' : waiting ? 'Waiting' : failed ? 'Failed' : 'Done'}
    />
  );
}
