import type { ReactNode } from 'react';

/** How a file differs in a preview. `diff` is drawn in place of the file, with a switch to it. */
export interface FileChange {
  status: 'added' | 'changed' | 'removed';
  diff?: ReactNode;
}
