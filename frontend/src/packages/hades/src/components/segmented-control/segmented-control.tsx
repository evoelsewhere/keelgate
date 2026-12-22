import * as React from 'react';
import { cva } from 'class-variance-authority';
import { cn } from '../../utils';
import { TOUCH_HEIGHT } from '../../touch-target';

/** @tier 1 — Zero keelgate domain knowledge. A row of mutually exclusive filters on one track. */

/** The faint track the options sit on. */
const segmentedControlVariants = cva([
  'inline-flex',
  // The track is as wide as its options, also in a box that scrolls them.
  'w-max',
  'gap-0.5',
  'rounded-md',
  'bg-foreground/[0.04]',
  'p-0.5',
]);

/**
 * One option on the track; `selected` draws it as an outlined surface, so the accent fill stays
 * with the primary action. Its radius is the track's less the padding, so it sits concentric.
 * The weight does not change with the choice, so no option changes width.
 */
const segmentedControlOptionVariants = cva(
  [
    'inline-flex',
    'h-7',
    TOUCH_HEIGHT,
    'cursor-pointer',
    'items-center',
    'justify-center',
    'gap-1.5',
    'whitespace-nowrap',
    'rounded-[calc(var(--radius-md)_-_2px)]',
    'border-none',
    'font-sans',
    'text-xs',
    'font-medium',
    'transition-colors',
    'focus-visible:outline-2',
    'focus-visible:-outline-offset-2',
    'focus-visible:outline-accent',
  ],
  {
    variants: {
      selected: {
        true: 'bg-surface text-foreground shadow-[inset_0_0_0_1px_var(--color-border)]',
        false: 'bg-transparent text-muted hover:text-foreground',
      },
      iconOnly: {
        true: ['w-7', 'px-0', 'pointer-coarse:min-w-10'],
        false: 'px-[11px]',
      },
    },
    defaultVariants: { selected: false, iconOnly: false },
  },
);

/** The trailing count, in the label's font and dimmed. */
const segmentedControlCountVariants = cva(['tabular-nums', 'text-subtle']);

export interface SegmentedControlOption {
  /** Stable value passed to `onChange`. */
  value: string;
  /** Visible label. */
  label: string;
  /** Draws only the icon; the label becomes the accessible name and the tooltip. */
  hideLabel?: boolean;
  /** Draws the label in the monospace font, for an identifier such as a resource type. */
  mono?: boolean;
  /** Optional leading icon, e.g. `<Icon name="clock" size="2xs" />`. */
  icon?: React.ReactNode;
  /** Optional trailing count, dimmed so it does not compete with the label. */
  count?: number | string;
}

export interface SegmentedControlProps extends Omit<
  React.HTMLAttributes<HTMLDivElement>,
  'onChange'
> {
  options: SegmentedControlOption[];
  /** Currently selected value. */
  value: string;
  onChange: (value: string) => void;
  /** Accessible name for the group. */
  'aria-label'?: string;
}

/**
 * SegmentedControl
 *
 * A row of mutually exclusive choices sharing one track: a filter over one list, or a view of it.
 * The chosen option is an outlined surface.
 *
 * Prefer `Tabs` when the options swap between genuinely different views rather
 * than filtering one.
 *
 * **Semantics.** A `group` of toggle buttons each carrying `aria-pressed`, not
 * a radio group. A radio group promises the roving-tabindex keyboard contract —
 * one tab stop for the set, arrow keys to move between options, selection
 * following focus — and this does not implement it. Announcing an honest set of
 * toggle buttons that Tab reaches individually beats announcing a contract the
 * keyboard does not honour. Rebuild on Radix ToggleGroup if the roving model is
 * ever wanted; the `options` API would not have to change.
 *
 * ```tsx
 * <SegmentedControl
 *   aria-label="Filter by kind"
 *   value={kind}
 *   onChange={setKind}
 *   options={[
 *     { value: 'all', label: 'All', icon: <Icon name="layers" size="2xs" />, count: 40 },
 *     { value: 'webhook', label: 'Webhook', count: 27 },
 *   ]}
 * />
 * ```
 */
const SegmentedControl = React.forwardRef<HTMLDivElement, SegmentedControlProps>(
  ({ options, value, onChange, className, ...props }, ref) => (
    <div
      ref={ref}
      role="group"
      data-slot="segmented-control"
      className={cn(segmentedControlVariants(), className)}
      {...props}
    >
      {options.map((o) => {
        const selected = o.value === value;
        return (
          <button
            key={o.value}
            type="button"
            aria-pressed={selected}
            data-slot="segmented-control-option"
            data-state={selected ? 'active' : 'inactive'}
            onClick={() => onChange(o.value)}
            className={cn(segmentedControlOptionVariants({ selected, iconOnly: !!o.hideLabel }))}
            {...(o.hideLabel && { 'aria-label': o.label, title: o.label })}
          >
            {o.icon}
            {!o.hideLabel && <span className={cn(o.mono && 'font-mono')}>{o.label}</span>}
            {!o.hideLabel && o.count !== undefined && (
              <span className={cn(segmentedControlCountVariants())}>{o.count}</span>
            )}
          </button>
        );
      })}
    </div>
  ),
);
SegmentedControl.displayName = 'SegmentedControl';

export { SegmentedControl, segmentedControlVariants, segmentedControlOptionVariants };
