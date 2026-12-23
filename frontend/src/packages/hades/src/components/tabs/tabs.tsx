'use client';

import * as React from 'react';
import * as TabsPrimitive from '@radix-ui/react-tabs';
import { cn } from '../../utils';
import { TOUCH_HEIGHT } from '../../touch-target';
import { Icon } from '../icon/icon';
import type { IconName } from '../icon/registry';

/** @tier 1 — Zero keelgate domain knowledge. Layered tab panels behind a shared trigger rail. */

/**
 * Tabs
 *
 * A set of layered sections — "tab panels" — each associated with a trigger
 * in a shared tab list. Built on the Radix UI Tabs primitive for correct
 * `role="tablist"` / `role="tab"` / `role="tabpanel"` semantics and full
 * keyboard navigation (arrow keys, Home, End).
 *
 * The active tab is indicated by a 2 px accent underline that sits on top of
 * the `TabsList` hairline.
 *
 * ```tsx
 * <Tabs defaultValue="spend">
 *   <TabsList>
 *     <TabsTrigger value="spend">Spend</TabsTrigger>
 *     <TabsTrigger value="tokens">Tokens</TabsTrigger>
 *   </TabsList>
 *   <TabsContent value="spend">…</TabsContent>
 *   <TabsContent value="tokens">…</TabsContent>
 * </Tabs>
 * ```
 */

// ─── Size + fill context ──────────────────────────────────────────────────────

type TabsSize = 'default' | 'compact';

interface TabsContextValue {
  size: TabsSize;
  fill: boolean;
}

/**
 * Carries the root's `size` and `fill` settings down to `TabsList`,
 * `TabsTrigger`, and `TabsContent` so a consumer sets density once on the
 * root rather than on every trigger.
 */
const TabsContext = React.createContext<TabsContextValue>({ size: 'default', fill: false });

// ── Size lookups ──────────────────────────────────────────────────────────────
// Full string literals required — Tailwind v4's static scanner cannot handle
// dynamic class construction.

const LIST_SIZE: Record<TabsSize, string> = {
  default: '',
  compact: 'px-[18px] gap-[2px]',
};

const TRIGGER_SIZE: Record<TabsSize, string> = {
  default: 'px-4 pb-2.5 pt-2 text-sm font-medium',
  compact:
    'inline-flex h-[38px] items-center px-3 text-[13px] font-medium data-[state=active]:font-semibold',
};

// ─── Root ─────────────────────────────────────────────────────────────────────

export interface TabsProps extends React.ComponentPropsWithoutRef<typeof TabsPrimitive.Root> {
  /**
   * Density of the tab rail, applied to every `TabsList` and `TabsTrigger`
   * beneath this root.
   *
   * - `'default'` — 14 px triggers on a comfortable rail.
   * - `'compact'` — a 38 px trigger row at 13 px, inset `0 18px` with 2 px
   *   between triggers. For dense inspectors and side panels.
   */
  size?: TabsSize;
  /**
   * When `true`, the root becomes a flex column that fills its parent and the
   * active `TabsContent` scrolls internally. Use when the tab rail must sit
   * flush below a panel header and stay pinned while only the panel content
   * scrolls. Default: `false`.
   */
  fill?: boolean;
}

/**
 * Tabs root.
 *
 * Pass `defaultValue` for uncontrolled usage or `value` + `onValueChange`
 * for controlled usage. `size` and `fill` reach the sub-components through
 * context, so they are set once here.
 */
const Tabs = React.forwardRef<React.ElementRef<typeof TabsPrimitive.Root>, TabsProps>(
  ({ className, size = 'default', fill = false, ...props }, ref) => {
    const context = React.useMemo<TabsContextValue>(() => ({ size, fill }), [size, fill]);
    return (
      <TabsContext.Provider value={context}>
        <TabsPrimitive.Root
          ref={ref}
          className={cn(fill && 'flex flex-col flex-1 min-h-0', className)}
          {...props}
        />
      </TabsContext.Provider>
    );
  },
);
Tabs.displayName = TabsPrimitive.Root.displayName;

// ─── TabsList ─────────────────────────────────────────────────────────────────

/** How wide an end of the strip fades; the active trigger stops short of it. */
const FADE_PX = 24;

/** Fades each end of the strip that has triggers beyond it, as no scrollbar is drawn. */
function fadeEnds(list: HTMLElement) {
  const before = list.scrollLeft > 1;
  const after = list.scrollLeft + list.clientWidth < list.scrollWidth - 1;
  const start = before ? `transparent, black ${FADE_PX}px` : 'black';
  const end = after ? `black calc(100% - ${FADE_PX}px), transparent` : 'black';
  list.style.maskImage = before || after ? `linear-gradient(to right, ${start}, ${end})` : '';
}

/** Moves the strip alone: `scrollIntoView` would scroll the page too. */
function showActive(list: HTMLElement) {
  const active = list.querySelector<HTMLElement>('[role=tab][data-state=active]');
  if (!active) return;
  const strip = list.getBoundingClientRect();
  const tab = active.getBoundingClientRect();
  const past = tab.right - (strip.right - FADE_PX);
  const short = strip.left + FADE_PX - tab.left;
  // A trigger wider than the strip shows its start.
  if (past > 0) list.scrollLeft = Math.max(0, list.scrollLeft + Math.min(past, -short));
  else if (short > 0) list.scrollLeft = Math.max(0, list.scrollLeft - short);
}

/**
 * TabsList
 *
 * The horizontal strip that houses `TabsTrigger` buttons. A hairline runs
 * along its bottom and the active trigger's underline sits on top of it.
 *
 * On a screen too narrow for its triggers the strip scrolls sideways on its own,
 * with no scrollbar drawn: an end with more beyond it fades out. It keeps the
 * active trigger in view, also when the strip or a trigger changes size. The
 * page around it never scrolls.
 */
const TabsList = React.forwardRef<
  React.ElementRef<typeof TabsPrimitive.List>,
  React.ComponentPropsWithoutRef<typeof TabsPrimitive.List>
>(({ className, ...props }, ref) => {
  const { size } = React.useContext(TabsContext);
  const listRef = React.useRef<React.ElementRef<typeof TabsPrimitive.List>>(null);
  React.useImperativeHandle(ref, () => listRef.current!);

  // Radix marks the active trigger with `data-state`, so watching it covers a click, the keyboard
  // and a value set from outside. Sizes are watched for a window that narrows, a font that loads
  // and a count that arrives.
  React.useEffect(() => {
    const list = listRef.current;
    if (!list) return;
    const settle = () => {
      showActive(list);
      fadeEnds(list);
    };
    const sizes = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(settle);
    const watchSizes = () => [list, ...list.children].forEach((el) => sizes?.observe(el));
    const fade = () => fadeEnds(list);
    settle();
    watchSizes();
    list.addEventListener('scroll', fade, { passive: true });
    const observer = new MutationObserver(() => {
      watchSizes();
      settle();
    });
    observer.observe(list, { attributeFilter: ['data-state'], subtree: true, childList: true });
    return () => {
      list.removeEventListener('scroll', fade);
      observer.disconnect();
      sizes?.disconnect();
    };
  }, []);

  return (
    <TabsPrimitive.List
      ref={listRef}
      data-slot="tabs-list"
      className={cn(
        'flex max-w-full items-end overflow-x-auto overscroll-x-contain [scrollbar-width:none]',
        // The hairline is a shadow inside the strip: a border would sit outside the scrolled area,
        // where the active underline cannot cover it.
        'shadow-[inset_0_-1px_0_0_var(--color-border-subtle)]',
        LIST_SIZE[size],
        className,
      )}
      {...props}
    />
  );
});
TabsList.displayName = TabsPrimitive.List.displayName;

// ─── TabsTrigger ──────────────────────────────────────────────────────────────

export interface TabsTriggerProps extends React.ComponentPropsWithoutRef<
  typeof TabsPrimitive.Trigger
> {
  /**
   * Optional leading icon, rendered at `size="xs"` before the label. When set,
   * the trigger switches to an inline-flex row with a 6 px gap; icon-less
   * triggers are unaffected.
   *
   * ```tsx
   * <TabsTrigger value="settings" icon="settings">Settings</TabsTrigger>
   * ```
   */
  icon?: IconName;
}

/**
 * TabsTrigger
 *
 * An individual tab button. Each trigger must have a `value` prop that
 * matches the corresponding `TabsContent` `value`. Pass `icon` for a leading
 * icon rendered before the label.
 *
 * Visual states:
 *   - Inactive  — muted text, transparent underline border
 *   - Hover     — foreground text, subtle border hint
 *   - Active    — foreground text, 2 px accent bottom border on top of the
 *                 TabsList hairline
 *   - Disabled  — 40 % opacity, pointer events off
 */
const TabsTrigger = React.forwardRef<
  React.ElementRef<typeof TabsPrimitive.Trigger>,
  TabsTriggerProps
>(({ className, icon, children, ...props }, ref) => {
  const { size } = React.useContext(TabsContext);
  return (
    <TabsPrimitive.Trigger
      ref={ref}
      className={cn(
        // Layout — keeps its width, so a narrow strip scrolls instead of squeezing its labels
        'shrink-0',
        // Size — padding, height, and type scale
        TRIGGER_SIZE[size],
        TOUCH_HEIGHT,
        // Flex row — always applied so icon and badge children get consistent spacing
        'inline-flex items-center gap-1.5',
        // Typography
        'leading-none whitespace-nowrap select-none',
        // Colour + transition
        'text-subtle transition-colors duration-150',
        // Bottom-border indicator (always present; transparent when inactive)
        'border-b-2 border-transparent',
        // Hover
        'hover:text-foreground',
        // Focus ring — inside the trigger, as the scrolling strip would cut off an outer one
        'rounded-t-sm focus-visible:outline-none focus-visible:shadow-[inset_0_0_0_2px_var(--color-accent)]',
        // Disabled
        'disabled:pointer-events-none disabled:opacity-40',
        // Active
        'data-[state=active]:text-foreground data-[state=active]:border-accent',
        className,
      )}
      {...props}
    >
      {icon ? <Icon name={icon} size="xs" /> : null}
      {children}
    </TabsPrimitive.Trigger>
  );
});
TabsTrigger.displayName = TabsPrimitive.Trigger.displayName;

// ─── TabsContent ──────────────────────────────────────────────────────────────

/**
 * TabsContent
 *
 * The panel rendered when its associated TabsTrigger is active. Adds top
 * spacing so the content sits comfortably below the tab rail.
 *
 * Under a `fill` root it takes the remaining column height and scrolls
 * internally, so the rail above it stays pinned.
 */
const TabsContent = React.forwardRef<
  React.ElementRef<typeof TabsPrimitive.Content>,
  React.ComponentPropsWithoutRef<typeof TabsPrimitive.Content>
>(({ className, ...props }, ref) => {
  const { size, fill } = React.useContext(TabsContext);
  return (
    <TabsPrimitive.Content
      ref={ref}
      className={cn(
        // Compact rails live inside a padded container (e.g. SidePanelBody),
        // which already supplies the spacing below the rail; adding more here
        // would double it.
        size === 'compact' ? 'pt-0' : 'pt-4',
        fill && 'flex-1 min-h-0 overflow-y-auto',
        'focus-visible:outline-none focus-visible:shadow-[0_0_0_2px_var(--color-background),0_0_0_4px_var(--color-accent)]',
        className,
      )}
      {...props}
    />
  );
});
TabsContent.displayName = TabsPrimitive.Content.displayName;

// ─── Exports ──────────────────────────────────────────────────────────────────

export { Tabs, TabsList, TabsTrigger, TabsContent };
