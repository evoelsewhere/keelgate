import * as React from 'react';
import { cn } from '../../utils';

export interface NavRowProps extends Omit<React.ComponentPropsWithoutRef<'div'>, 'className'> {
  /** A control after the item, such as the toggle that opens a branch's children. */
  action?: React.ReactNode;
  className?: never;
}

/**
 * NavRow
 *
 * One row of a sidebar list: a nav item that takes the width, with an optional action on its
 * right, such as the chevron that opens an item's child pages.
 *
 * ```tsx
 * <NavRow action={<Button aria-label="Show Skills pages" … />}>
 *   <NavItem asChild icon={<Icon name="box" />}><a href="/catalogs">Skills</a></NavItem>
 * </NavRow>
 * ```
 */
const NavRow = React.forwardRef<HTMLDivElement, NavRowProps>(
  ({ action, children, ...props }, ref) => (
    <div
      ref={ref}
      data-slot="nav-row"
      className={cn('flex w-full min-w-0 items-center rounded-md')}
      {...props}
    >
      <div data-slot="nav-row-item" className="min-w-0 flex-1">
        {children}
      </div>
      {action && (
        <span data-slot="nav-row-action" className="ml-0.5 flex shrink-0 items-center">
          {action}
        </span>
      )}
    </div>
  ),
);
NavRow.displayName = 'NavRow';

export { NavRow };
