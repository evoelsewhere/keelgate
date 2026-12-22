'use client';

import * as React from 'react';
import { Collapsible, CollapsibleContent } from '../collapsible';
import { cn } from '../../utils';
import { TOUCH_HEIGHT } from '../../touch-target';

export interface NavSectionProps extends Omit<
  React.ComponentPropsWithoutRef<'div'>,
  'className' | 'children'
> {
  /** The group's name. */
  label: string;
  /** Whether the group's items are shown. */
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** A count or status shown after the label while the group is folded and unfolded. */
  badge?: React.ReactNode;
  /** What the badge counts, for screen readers. */
  badgeLabel?: string;
  /** The status the badge carries, drawn as a dot beside the count. @default 'neutral' */
  badgeTone?: 'neutral' | 'pending' | 'error';
  /**
   * The icon rail: no label row and no folding, so the items of every group sit in one column.
   * Groups are told apart by the space between them.
   */
  rail?: boolean;
  children: React.ReactNode;
  className?: never;
}

/**
 * NavSection
 *
 * A labelled group of sidebar items. The label row folds the group and shows an optional count.
 * In the icon rail the label row goes and the group stays open.
 *
 * ```tsx
 * <NavSection label="Control Plane" open={open} onOpenChange={setOpen} badge={2}>
 *   <NavRow>…</NavRow>
 * </NavSection>
 * ```
 */
const NavSection = React.forwardRef<HTMLDivElement, NavSectionProps>(
  (
    {
      label,
      open,
      onOpenChange,
      badge,
      badgeLabel,
      badgeTone = 'neutral',
      rail = false,
      children,
      ...props
    },
    ref,
  ) => {
    const labelId = React.useId();
    const hasBadge = badge !== undefined && badge !== null && badge !== false;

    if (rail) {
      return (
        <div
          ref={ref}
          role="group"
          aria-label={label}
          data-slot="nav-section"
          data-rail
          className="flex flex-col gap-0.5"
          {...props}
        >
          {children}
        </div>
      );
    }

    return (
      <Collapsible open={open} onOpenChange={onOpenChange} asChild>
        <div
          ref={ref}
          role="group"
          aria-labelledby={labelId}
          data-slot="nav-section"
          data-state={open ? 'open' : 'closed'}
          className="flex flex-col"
          {...props}
        >
          <div
            data-slot="nav-section-header"
            className="group/section relative flex min-h-7 items-center"
          >
            <button
              type="button"
              aria-expanded={open}
              onClick={() => onOpenChange(!open)}
              className={cn(
                'flex min-w-0 flex-1 items-center gap-1 rounded-md px-3 py-1',
                TOUCH_HEIGHT,
                'text-left text-xs font-medium text-subtle',
                'transition-colors duration-150 hover:text-foreground',
                'focus-visible:outline-none focus-visible:shadow-[0_0_0_2px_var(--color-background),0_0_0_4px_var(--color-accent)]',
              )}
            >
              <svg
                aria-hidden="true"
                viewBox="0 0 16 16"
                className={cn(
                  'size-3 shrink-0 transition-transform duration-150',
                  open ? 'rotate-90' : 'rotate-0',
                )}
                fill="none"
                stroke="currentColor"
                strokeWidth="1.75"
                strokeLinecap="round"
                strokeLinejoin="round"
              >
                <path d="M6 3.5 10.5 8 6 12.5" />
              </svg>
              <span id={labelId} className="min-w-0 flex-1 truncate">
                {label}
              </span>
              {hasBadge && (
                <span
                  data-slot="nav-section-badge"
                  aria-label={badgeLabel}
                  className="inline-flex shrink-0 items-center gap-1 rounded-full px-1.5 py-0.5 text-[11px] font-medium leading-none tabular-nums text-muted shadow-[0_0_0_1px_var(--color-border-subtle)]"
                >
                  {badgeTone !== 'neutral' && (
                    <span
                      aria-hidden="true"
                      className={cn(
                        'size-1.5 shrink-0 rounded-full',
                        badgeTone === 'error' ? 'bg-status-error' : 'bg-status-pending',
                      )}
                    />
                  )}
                  {badge}
                </span>
              )}
            </button>
          </div>
          <CollapsibleContent data-slot="nav-section-content">
            <div className="flex flex-col gap-px pb-1">{children}</div>
          </CollapsibleContent>
        </div>
      </Collapsible>
    );
  },
);
NavSection.displayName = 'NavSection';

export { NavSection };
