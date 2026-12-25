import * as React from 'react';
import { cva, type VariantProps } from 'class-variance-authority';
import { cn } from '../../utils';
import { TOUCH_HEIGHT } from '../../touch-target';

/**
 * NavItem variants — active, default and disabled states across two sizes.
 *
 * The active state is a grey fill with primary text and an accent icon, marking the current
 * location in the control plane. Hover is the same grey one step lighter; colour is never used
 * for a fill (DESIGN.md: blue marks the interactive state, status colours stay dots).
 *
 * Size variants:
 *   md — standard sidebar navigation (14px text, 32px row) — the default
 *   sm — child items and compact lists such as conversation history (13px text, 28px row)
 */
const navItemVariants = cva(
  [
    'relative flex items-center gap-2.5 w-full min-w-0',
    'rounded-md px-3',
    'font-normal leading-none',
    'transition-colors duration-150',
    'focus-visible:outline-none focus-visible:shadow-[0_0_0_2px_var(--color-background),0_0_0_4px_var(--color-accent)]',
    'select-none cursor-pointer',
    '[&_svg]:shrink-0 [&_svg]:pointer-events-none',
    TOUCH_HEIGHT,
  ],
  {
    variants: {
      state: {
        /** Currently active route: grey fill, primary text, accent icon. */
        active:
          'bg-foreground/[0.07] text-foreground font-medium [&_[data-slot=nav-item-icon]]:text-accent',

        /** Default / inactive — ghost-like, fills grey and brightens on hover. */
        default: 'text-muted hover:bg-foreground/[0.05] hover:text-foreground',

        /** Disabled — pointer events off, reduced opacity. */
        disabled: 'text-subtle opacity-50 pointer-events-none',
      },

      /**
       * Size — controls text scale, padding, and icon size.
       *
       *   md — standard sidebar navigation; use for primary nav links
       *   sm — compact lists such as child items or chat history; reduces vertical rhythm so
       *        more items fit without scrolling
       */
      size: {
        /** Standard sidebar navigation — 14px text, 32px row, 16px icons. */
        md: 'min-h-8 py-1.5 text-sm [&_svg]:size-4',
        /** Compact list items — 13px text, 28px row, 14px icons. */
        sm: 'min-h-7 py-1 text-[13px] [&_svg]:size-3.5',
      },

      /**
       * Collapsed — the icon-only form of the sidebar rail. The label stays for screen readers,
       * the count turns into a dot on the icon.
       */
      collapsed: {
        true: 'justify-center px-0 gap-0',
        false: '',
      },
    },
    defaultVariants: {
      state: 'default',
      size: 'md',
      collapsed: false,
    },
  },
);

/** The status a badge carries as a dot beside its count. `neutral` shows the count alone. */
export type NavItemBadgeTone = 'neutral' | 'pending' | 'error' | 'healthy';

const BADGE_DOT: Record<Exclude<NavItemBadgeTone, 'neutral'>, string> = {
  pending: 'bg-status-pending',
  error: 'bg-status-error',
  healthy: 'bg-status-healthy',
};

export interface NavItemProps
  extends
    React.HTMLAttributes<HTMLElement>,
    React.RefAttributes<HTMLElement>,
    Omit<VariantProps<typeof navItemVariants>, 'collapsed'> {
  /**
   * Optional icon rendered before the label. Accepts any React element —
   * best paired with a Lucide icon sized to the NavItem's `size` variant.
   */
  icon?: React.ReactNode;

  /**
   * Optional counter badge rendered after the label (e.g. runs needing attention).
   * Keep values short (< 3 digits) to avoid truncation.
   */
  badge?: React.ReactNode;

  /** The status the badge carries, drawn as a dot beside the count. @default 'neutral' */
  badgeTone?: NavItemBadgeTone;

  /** What the badge counts, for screen readers. @default `${badge} items` */
  badgeLabel?: string;

  /** `lg` draws the icon at 18px, for thin two-tone icons that look small at the row's own size. */
  iconSize?: 'md' | 'lg';
  /**
   * Icon-only form for a collapsed sidebar rail. The label stays in the DOM for screen readers
   * and as the accessible name; the badge becomes a dot on the icon.
   */
  collapsed?: boolean;

  /**
   * When true, merges NavItem styles into the immediate child element and
   * composes icon + label + badge as that child's content. Use with Next.js
   * `<Link>` or `<a>` for client-side routing.
   *
   * NOTE: We do NOT use Radix `Slot` here because Slot calls
   * `React.Children.only` on NavItem's children, which throws when we render
   * the icon-span / label-span / badge-span triple. Instead we use
   * `React.cloneElement` directly so that all three children can be composed
   * freely while still delegating the root element to the caller.
   *
   * ```tsx
   * <NavItem state="active" asChild>
   *   <a href="/agents">Agents</a>
   * </NavItem>
   * ```
   */
  asChild?: boolean;
}

/**
 * NavItem
 *
 * A sidebar navigation entry that carries icon, label, optional badge, and
 * active-state styling. Use `asChild` with Next.js `<Link>` or `<a>` to
 * preserve client-side routing while applying the full NavItem appearance.
 *
 * The three states — `default`, `active`, `disabled` — map to the route's
 * relationship to the current location and its availability.
 *
 * Standard primary navigation:
 *
 * ```tsx
 * <NavItem icon={<Icon name="bot" />} state="active" asChild>
 *   <a href="/agents">Agents</a>
 * </NavItem>
 * ```
 *
 * With a counter badge that carries a status:
 *
 * ```tsx
 * <NavItem icon={<Icon name="play-circle" />} badge={3} badgeTone="pending" badgeLabel="3 runs running">
 *   Runs
 * </NavItem>
 * ```
 *
 * In a collapsed rail the label is read by screen readers and shown by the caller's tooltip:
 *
 * ```tsx
 * <NavItem collapsed icon={<Icon name="bot" />} asChild>
 *   <a href="/agents">Agents</a>
 * </NavItem>
 * ```
 */
function NavItem({
  className,
  state,
  size,
  iconSize = 'md',
  icon,
  badge,
  badgeTone = 'neutral',
  badgeLabel,
  collapsed = false,
  asChild = false,
  children,
  ref,
  ...props
}: NavItemProps) {
  const itemClass = cn(
    navItemVariants({ state, size, collapsed }),
    iconSize === 'lg' && '[&_svg]:size-[18px]',
    className,
  );
  const hasBadge = badge !== undefined && badge !== null && badge !== false;
  const resolvedBadgeLabel = badgeLabel ?? `${badge} items`;

  // Composes icon + label + badge around a given label node.
  const composeContent = (label: React.ReactNode) => (
    <>
      {icon && (
        <span aria-hidden="true" data-slot="nav-item-icon" className="relative shrink-0">
          {icon}
          {collapsed && hasBadge && (
            <span
              data-slot="nav-item-badge-dot"
              className={cn(
                'absolute -right-1 -top-1 size-2 rounded-full ring-2 ring-canvas',
                badgeTone === 'neutral' ? 'bg-foreground' : BADGE_DOT[badgeTone],
              )}
            />
          )}
        </span>
      )}
      <span data-slot="nav-item-label" className={cn(collapsed ? 'sr-only' : 'flex-1 truncate')}>
        {label}
      </span>
      {hasBadge &&
        (collapsed ? (
          <span className="sr-only">{resolvedBadgeLabel}</span>
        ) : (
          <span
            data-slot="nav-item-badge"
            aria-label={resolvedBadgeLabel}
            className={cn(
              'ml-auto inline-flex shrink-0 items-center justify-center gap-1 rounded-full px-1.5 py-0.5',
              'min-w-[1.25rem] text-center text-[11px] font-medium leading-none tabular-nums',
              'text-muted shadow-[0_0_0_1px_var(--color-border-subtle)]',
            )}
          >
            {badgeTone !== 'neutral' && (
              <span
                aria-hidden="true"
                className={cn('size-1.5 shrink-0 rounded-full', BADGE_DOT[badgeTone])}
              />
            )}
            {badge}
          </span>
        ))}
    </>
  );

  // asChild: clone the single child, merge NavItem classes onto it, and
  // replace its children with the composed icon+label+badge content.
  // We avoid Radix Slot because Slot.render calls React.Children.only on
  // NavItem's own children — which throws when icon/label/badge are present
  // as three separate nodes.
  //
  // Note: `ref` is intentionally not forwarded in asChild mode — passing a
  // React.Ref value into cloneElement triggers the react-hooks/refs lint rule
  // ("cannot access refs during render"). In asChild mode the consumer owns
  // the element and can attach their own ref to it directly.
  if (asChild) {
    const child = React.Children.only(children) as React.ReactElement<
      React.HTMLAttributes<HTMLElement>
    >;
    return React.cloneElement(child, {
      className: cn(itemClass, child.props.className),
      'data-slot': 'nav-item',
      'data-size': size ?? 'md',
      ...(props as React.HTMLAttributes<HTMLElement>),
      children: composeContent(child.props.children),
    } as React.HTMLAttributes<HTMLElement>);
  }

  return (
    <button
      ref={ref as React.Ref<HTMLButtonElement>}
      type="button"
      data-slot="nav-item"
      data-size={size ?? 'md'}
      className={itemClass}
      {...(props as React.HTMLAttributes<HTMLButtonElement>)}
    >
      {composeContent(children)}
    </button>
  );
}

NavItem.displayName = 'NavItem';

export { NavItem, navItemVariants };
