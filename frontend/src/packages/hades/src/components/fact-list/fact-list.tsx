'use client';

/** @tier 1 — Zero keelgate domain knowledge. Could be extracted to a standalone library. */

import * as React from 'react';
import { cn } from '../../utils';
import { CopyButton } from '../copy-button';

export interface Fact {
  label: string;
  value: React.ReactNode;
  /** Draw the value in the mono face, for ids and other text a person copies or types. */
  mono?: boolean;
  /** When set, the value ends in a button that copies this text. */
  copy?: string;
}

export interface FactListProps {
  facts: Fact[];
  /** Puts each value under its label, for values too long for a column. */
  stacked?: boolean;
}

/**
 * FactList
 *
 * Label and value pairs for a detail rail or a dialog, as a description list: two columns, the
 * label two fifths wide, or each value under its label with `stacked`.
 *
 * ```tsx
 * <FactList facts={[{ label: 'Model', value: 'claude-sonnet-4-6', mono: true }]} />
 * ```
 */
const FactList = React.forwardRef<HTMLDListElement, FactListProps>(
  ({ facts, stacked = false }, ref) => (
    <dl ref={ref} data-slot="fact-list" className="m-0 min-w-0">
      {facts.map((fact) => (
        <div
          key={fact.label}
          className={cn(
            'py-1.5 text-sm leading-normal',
            stacked
              ? 'flex flex-col gap-0.5'
              : 'grid grid-cols-[minmax(0,2fr)_minmax(0,3fr)] items-start gap-3',
          )}
        >
          <dt className="min-w-0 text-muted [overflow-wrap:anywhere]">{fact.label}</dt>
          <dd className="m-0 flex min-w-0 items-start gap-2 text-foreground">
            <span
              className={cn('min-w-0 flex-1 [overflow-wrap:anywhere]', fact.mono && 'font-mono')}
            >
              {fact.value}
            </span>
            {fact.copy !== undefined && (
              // The button is taller than a line of text; the margin keeps the row its height.
              <span className="-my-1 shrink-0">
                <CopyButton value={fact.copy} label={`Copy ${fact.label}`} />
              </span>
            )}
          </dd>
        </div>
      ))}
    </dl>
  ),
);
FactList.displayName = 'FactList';

export { FactList };
