'use client';

import * as React from 'react';
import { Collapsible, CollapsibleContent } from '../collapsible';
import { cn } from '../../utils';

export interface NavBranchProps extends Omit<
  React.ComponentPropsWithoutRef<'div'>,
  'className' | 'children'
> {
  /** The parent row: a `NavRow` with the item and the control that toggles the branch. */
  row: React.ReactNode;
  /** The child rows. */
  children: React.ReactNode;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  className?: never;
}

/**
 * NavBranch
 *
 * A sidebar item with child items. The parent row stays in view and the children slide open
 * beneath it, set in from the left with a hairline marking the branch. Open state is controlled
 * so the sidebar can keep the parent of the active route open and remember what a person opened.
 *
 * ```tsx
 * <NavBranch open={open} onOpenChange={setOpen} row={<NavRow …>…</NavRow>}>
 *   <NavRow>…</NavRow>
 * </NavBranch>
 * ```
 */
const NavBranch = React.forwardRef<HTMLDivElement, NavBranchProps>(
  ({ row, children, open, onOpenChange, ...props }, ref) => (
    <Collapsible open={open} onOpenChange={onOpenChange} asChild>
      <div ref={ref} data-slot="nav-branch" data-state={open ? 'open' : 'closed'} {...props}>
        {row}
        <CollapsibleContent data-slot="nav-branch-children">
          <div
            className={cn(
              'ml-[1.375rem] mt-0.5 flex flex-col gap-0.5 pl-2',
              'shadow-[inset_1px_0_0_var(--color-border-subtle)]',
            )}
          >
            {children}
          </div>
        </CollapsibleContent>
      </div>
    </Collapsible>
  ),
);
NavBranch.displayName = 'NavBranch';

export { NavBranch };
