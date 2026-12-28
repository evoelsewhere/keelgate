/** @tier 1 — Zero keelgate domain knowledge. A page's summary figures between two hairlines. */

import * as React from 'react';
import { cn } from '../../utils';
import { Skeleton } from '../skeleton';
import { StatusDot } from '../status-dot';

export interface Metric {
  /** Stable key of the figure. */
  id: string;
  label: string;
  value: React.ReactNode;
  /** A short note under the value, such as "38 triggered, 8 manual". Two lines at most. */
  hint?: React.ReactNode;
  /** Draws a status dot before the hint. */
  tone?: 'healthy' | 'degraded' | 'error';
  /** Makes the figure a filter: the cell becomes a toggle button. */
  onSelect?: () => void;
  selected?: boolean;
}

export interface MetricStripProps {
  /** Up to six figures. */
  metrics: Metric[];
  /** Keeps the labels and draws a placeholder of each value's height. */
  loading?: boolean;
  /** Accessible name of the strip. */
  'aria-label': string;
}

/** Columns from `md`; below it the strip has two. */
const COLUMNS: Record<number, string> = {
  1: 'md:grid-cols-1',
  2: 'md:grid-cols-2',
  3: 'md:grid-cols-3',
  4: 'md:grid-cols-4',
  // Five or six figures are too narrow in one row beside the side rail.
  5: 'md:grid-cols-6 lg:grid-cols-5',
  6: 'md:grid-cols-3 lg:grid-cols-6',
};

/** A hairline above and below holds the figures together; space parts them. */
const STRIP = 'grid grid-cols-2 border-y border-border-subtle';

const CELL = 'flex min-w-0 flex-col gap-0.5 py-3 text-left md:py-3.5';
/** A strip that only reads starts its figures on the page's left edge. */
const FLUSH = 'pr-4';
/** A strip that filters keeps room inside the ring and tint of each cell. */
const INSET = 'px-3 md:px-4';
/** On a phone an odd last figure takes the whole row. */
const LAST_ODD = 'max-md:last:odd:col-span-2';
/** Five figures from `md` to `lg`: a row of three over a row of two, each as wide as the card. */
const OF_FIVE = 'md:max-lg:col-span-2 md:max-lg:nth-[n+4]:col-span-3';

const SELECTABLE = [
  'cursor-pointer border-none font-sans transition-colors hover:bg-foreground/[0.04]',
  // The rings are drawn on a rounded overlay, so the cell itself stays square.
  "relative after:pointer-events-none after:absolute after:inset-0 after:rounded-lg after:content-['']",
  'focus-visible:outline-none',
  'focus-visible:after:shadow-[inset_0_0_0_2px_var(--color-accent),inset_0_0_0_4px_var(--color-surface)]',
];
const SELECTED = 'after:shadow-[inset_0_0_0_1px_var(--color-border)]';

interface PartProps {
  metric: Metric;
  loading: boolean;
}

/** The label, value and hint of a cell, as `dt`/`dd` in a list and as spans elsewhere. */
function Parts({ metric, loading, list }: PartProps & { list: boolean }) {
  const Label = list ? 'dt' : 'span';
  const Detail = list ? 'dd' : 'span';
  const { hint, tone, value } = metric;
  const text = typeof value === 'string' || typeof value === 'number' ? String(value) : undefined;
  return (
    <>
      <Label className="truncate text-[13px] font-medium leading-5 text-muted" title={metric.label}>
        {metric.label}
      </Label>
      {/* The placeholder sits in a box of the value's line height, so nothing moves. */}
      <Detail
        className="m-0 block h-7 truncate text-xl font-semibold leading-7 tabular-nums text-foreground md:h-8 md:text-2xl md:leading-8"
        {...(!loading && text !== undefined && { title: text })}
      >
        {loading ? (
          <span data-slot="metric-placeholder" className="flex h-full items-center">
            <span className="sr-only">Loading</span>
            <Skeleton shape="block" width="half" size="md" />
          </span>
        ) : (
          value
        )}
      </Detail>
      {hint !== undefined && (
        <Detail
          className="m-0 flex min-h-5 min-w-0 items-start gap-1.5 text-[13px] leading-5 text-subtle"
          {...(!loading && typeof hint === 'string' && { title: hint })}
        >
          {!loading && (
            <>
              {tone && (
                // As tall as one line, so the dot stays beside the first of two.
                <span className="flex h-5 shrink-0 items-center">
                  <StatusDot status={tone} size="sm" aria-hidden />
                </span>
              )}
              <span className="line-clamp-2 min-w-0 break-words">{hint}</span>
            </>
          )}
        </Detail>
      )}
    </>
  );
}

/**
 * MetricStrip
 *
 * Up to six figures between two hairlines. A figure with `onSelect` filters the list
 * below it and reports itself as pressed.
 *
 * ```tsx
 * <MetricStrip
 *   aria-label="Run figures"
 *   metrics={[
 *     { id: 'runs', label: 'Runs', value: 46, hint: '38 triggered, 8 manual' },
 *     { id: 'failed', label: 'Failed', value: 3, tone: 'error', onSelect, selected },
 *   ]}
 * />
 * ```
 */
const MetricStrip = React.forwardRef<HTMLElement, MetricStripProps>(
  ({ metrics, loading = false, 'aria-label': label }, ref) => {
    // A list of terms and details holds no buttons, so a strip that filters is a group instead.
    const list = !metrics.some((m) => m.onSelect);
    const cell = cn(CELL, list ? FLUSH : INSET, LAST_ODD, metrics.length === 5 && OF_FIVE);
    const Root = (list ? 'dl' : 'div') as React.ElementType;

    return (
      <Root
        ref={ref}
        data-slot="metric-strip"
        aria-label={label}
        aria-busy={loading || undefined}
        {...(!list && { role: 'group' })}
        className={cn(STRIP, 'm-0', COLUMNS[Math.min(Math.max(metrics.length, 1), 6)])}
      >
        {metrics.map((metric) =>
          metric.onSelect ? (
            <button
              key={metric.id}
              type="button"
              data-slot="metric"
              aria-pressed={metric.selected ?? false}
              onClick={metric.onSelect}
              className={cn(cell, SELECTABLE, metric.selected && SELECTED)}
            >
              <Parts metric={metric} loading={loading} list={false} />
            </button>
          ) : (
            <div key={metric.id} data-slot="metric" className={cell}>
              <Parts metric={metric} loading={loading} list={list} />
            </div>
          ),
        )}
      </Root>
    );
  },
);
MetricStrip.displayName = 'MetricStrip';

export { MetricStrip };
