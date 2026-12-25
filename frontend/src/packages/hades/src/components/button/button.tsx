import * as React from 'react';
import { Slot } from '@radix-ui/react-slot';
import { cva, type VariantProps } from 'class-variance-authority';
import { cn } from '../../utils';
import { TOUCH_HEIGHT, TOUCH_SQUARE } from '../../touch-target';

/**
 * Button variants — all sizes, shapes, and intents live here.
 *
 * ADR SD-2: variants are defined with CVA so callers compose classes without
 * conditional string building.
 */
const buttonVariants = cva(
  // Base: layout, typography, focus ring, transition
  // Note: `rounded-*` is NOT in the base — it lives in the `shape` variant so
  // callers can independently change border-radius without fighting the base.
  [
    'inline-flex items-center justify-center gap-2',
    'font-medium text-sm leading-none',
    'whitespace-nowrap select-none cursor-pointer',
    'transition-colors duration-150',
    'focus-visible:outline-none focus-visible:shadow-[0_0_0_2px_var(--color-background),0_0_0_4px_var(--color-accent)]',
    'disabled:pointer-events-none disabled:opacity-40',
    '[&_svg]:pointer-events-none [&_svg]:size-4 [&_svg]:shrink-0',
    // Every size is a 40 px target under a finger; under a mouse the size below stands.
    TOUCH_HEIGHT,
  ],
  {
    variants: {
      variant: {
        /** Primary CTA — accent fill */
        default: 'bg-accent text-accent-foreground hover:bg-accent-hover',

        /** Secondary — quiet grey fill, no border */
        secondary: 'bg-foreground/[0.06] text-foreground hover:bg-foreground/[0.1]',

        /** Field — looks like the search field it opens, on the canvas of the sidebar */
        field: 'bg-surface text-subtle shadow-sm hover:text-foreground',

        /** Outline — transparent with a quiet line; the label tells what it is */
        outline:
          'bg-transparent text-foreground border border-foreground/[0.14] hover:bg-foreground/[0.05]',

        /** Ghost — no border, subtle hover */
        ghost: 'bg-transparent text-foreground hover:bg-foreground/[0.05]',

        /**
         * Muted — like ghost but starts at a dimmed text colour and brightens
         * on hover. Use for secondary icon-label actions (e.g. Clear, Dismiss)
         * that should recede visually until the user focuses them.
         */
        muted: 'bg-transparent text-subtle hover:text-foreground hover:bg-foreground/[0.05]',

        /** Accent outline — semi-transparent accent background with accent-coloured border and text. Use for active filter chips and selected toggles. */
        'accent-outline': 'bg-accent/10 text-accent border border-accent hover:bg-accent/15',

        /** Outline muted — transparent background with subtle-coloured border and text. Use for inactive filter chips. */
        'outline-muted':
          'bg-transparent text-subtle border border-border-subtle hover:bg-foreground/[0.05] hover:text-foreground',

        /** Destructive — error intent */
        destructive:
          'bg-status-error/15 text-status-error border border-status-error/30 hover:bg-status-error/25',

        /** Warning — degraded intent, for a consequential action that is not irreversible */
        warning:
          'bg-status-degraded/15 text-status-degraded border border-status-degraded/30 hover:bg-status-degraded/25',
      },

      size: {
        /**
         * Extra-small — compact pill actions (e.g. chat send button, tag chips).
         * Pairs with `shape="pill"` for fully rounded compact buttons.
         */
        xs: 'h-7 px-3 gap-1.5 text-xs',
        /** Small — secondary actions, dense toolbars. */
        sm: 'h-8 px-3 text-xs',
        /** Medium (default) — primary actions, form submits. */
        md: 'h-9 px-4',
        /** Large — prominent hero or modal CTAs. */
        lg: 'h-10 px-6 text-base',
        /** Extra-large — 48 px touch targets for mobile-first layouts. */
        xl: 'h-12 px-6 text-base',
        /**
         * Icon (square, medium) — icon-only buttons at standard touch target.
         * Always pair with an `aria-label`.
         */
        icon: ['h-9 w-9 p-0', TOUCH_SQUARE],
        /**
         * Icon-sm (square, small) — icon-only buttons in tight contexts such as
         * code block toolbars, inline actions, and dense list rows.
         * Always pair with an `aria-label`.
         */
        'icon-sm': ['h-7 w-7 p-0', TOUCH_SQUARE],
        /**
         * Toolbar — an icon-only button of the window's own chrome, such as the one that folds the
         * sidebar: a 20px icon in a soft 32px square. Always pair with an `aria-label`.
         */
        toolbar: ['h-8 w-8 p-0 [&_svg]:size-5', TOUCH_SQUARE],
        /**
         * Tile — card-style option selector. Height expands with content;
         * padding and layout are owned by the child Stack. Use with `fullWidth`
         * and a `Stack grow` child for equal-height card grids.
         */
        tile: 'h-auto whitespace-normal p-0 justify-start items-start',
      },

      /**
       * Shape — controls the border-radius independently of size and variant.
       * Keeping shape separate lets callers combine any size with any radius
       * without needing per-combination overrides.
       *
       *   default — rounded-md, the standard Hades radius
       *   pill    — rounded-full, for compact action chips and send buttons
       */
      shape: {
        /** Standard Hades radius — use for the vast majority of buttons. */
        default: 'rounded-md',
        /**
         * Pill — fully rounded. Use for compact chat-style send buttons, tag
         * chips, and model-selector toggles.
         *
         * ```tsx
         * <Button size="xs" shape="pill"><Send />Send</Button>
         * ```
         */
        pill: 'rounded-full',
        /** Soft — a rounder square, for the `toolbar` size. */
        soft: 'rounded-[9px]',
        /** Square — no border-radius. Use for list-row buttons that sit inside a divided card. */
        square: 'rounded-none',
      },
    },

    defaultVariants: {
      variant: 'default',
      size: 'md',
      shape: 'default',
    },
  },
);

export type ButtonSize = NonNullable<VariantProps<typeof buttonVariants>['size']>;

// Static lookup: maps a size to the lg: overrides that restore it on desktop.
// Tailwind v4's static scanner requires full class strings to appear verbatim.
const responsiveSizeOverrides: Record<ButtonSize, string> = {
  xs: 'lg:h-7 lg:px-3 lg:gap-1.5 lg:text-xs',
  sm: 'lg:h-8 lg:px-3 lg:text-xs',
  md: 'lg:h-9 lg:px-4 lg:text-sm',
  lg: 'lg:h-10 lg:px-6 lg:text-base',
  xl: 'lg:h-12 lg:px-6 lg:text-base',
  icon: 'lg:h-9 lg:w-9 lg:p-0',
  'icon-sm': 'lg:h-7 lg:w-7 lg:p-0',
  toolbar: 'lg:h-8 lg:w-8 lg:p-0',
  tile: 'lg:h-auto lg:whitespace-normal lg:p-0 lg:justify-start lg:items-start',
};

export interface ButtonProps
  extends React.ButtonHTMLAttributes<HTMLButtonElement>, VariantProps<typeof buttonVariants> {
  /**
   * When true, renders the button's children inside a `Slot` so the button
   * styles are applied to the child element (e.g. a Next.js `<Link>`).
   */
  asChild?: boolean;

  /**
   * Overrides the effective size below the `lg` breakpoint. Use when the same
   * button needs a larger touch target on mobile without changing its desktop
   * appearance.
   *
   * ```tsx
   * <Button size="lg" responsiveSize="xl">Continue</Button>
   * // → xl (48px) below lg, lg (40px) at lg and above
   * ```
   */
  responsiveSize?: ButtonSize;

  /**
   * When true, the button stretches to fill its container. Content remains
   * centred (the default). For left-aligned content wrap the button in a
   * layout element — avoid passing `className` directly to `<Button>` outside
   * the Hades package, which is blocked by the `no-hades-classname` ESLint rule.
   *
   * Equivalent to adding `w-full` without reaching for `className`.
   *
   * ```tsx
   * <Button variant="outline" fullWidth>
   *   <PenSquare /> New chat
   * </Button>
   * ```
   */
  fullWidth?: boolean;

  /**
   * When true, the button renders at reduced opacity (30%) and becomes fully
   * opaque on hover. Use for contextual toggle actions that should recede
   * visually in their "off" state (e.g. a favourites heart button).
   *
   * ```tsx
   * <Button variant="ghost" size="icon-sm" dim={!isFavourite}>
   *   <Icon name="heart" size="2xs" filled={isFavourite} />
   * </Button>
   * ```
   */
  dim?: boolean;

  /**
   * When true, applies a semi-transparent accent background without changing
   * the border or text colour. Use for list-row selection where only the fill
   * should indicate the active item.
   *
   * ```tsx
   * <Button variant="ghost" shape="square" selected={isSelected}>…</Button>
   * ```
   */
  selected?: boolean;
}

/**
 * Button
 *
 * The primary interactive element of the Hades design system. Supports eight
 * visual variants (`default`, `secondary`, `outline`, `outline-muted`, `ghost`,
 * `muted`, `accent-outline`, `destructive`, `warning`), eight sizes (`xs`, `sm`, `md`,
 * `lg`, `xl`, `icon`, `icon-sm`, `tile`), and three shapes (`default`, `pill`,
 * `square`).
 *
 * Use `asChild` to apply button styles to an arbitrary child element such as
 * a router link. Use `fullWidth` to stretch the button across its container
 * (content stays centred); wrap in a layout element for left-aligned content
 * (do not pass `className` to `<Button>` outside the Hades package).
 *
 * ```tsx
 * <Button>Deploy agent</Button>
 * <Button variant="secondary" size="sm">Cancel</Button>
 * <Button variant="muted" size="sm"><RotateCcw />Clear</Button>
 * <Button size="xs" shape="pill"><Send />Send</Button>
 * <Button variant="outline" fullWidth><PenSquare />New chat</Button>
 * <Button size="icon" variant="ghost" aria-label="Copy"><Copy /></Button>
 * <Button size="icon-sm" variant="ghost" aria-label="Copy"><Copy /></Button>
 * <Button asChild><Link href="/agents">View agents</Link></Button>
 * ```
 */
const Button = React.forwardRef<HTMLButtonElement, ButtonProps>(
  (
    {
      className,
      variant,
      size,
      shape,
      responsiveSize,
      fullWidth = false,
      asChild = false,
      dim = false,
      selected = false,
      ...props
    },
    ref,
  ) => {
    const Comp = asChild ? Slot : 'button';
    return (
      <Comp
        ref={ref}
        className={cn(
          responsiveSize
            ? buttonVariants({ variant, size: responsiveSize, shape })
            : buttonVariants({ variant, size, shape }),
          responsiveSize && size && responsiveSizeOverrides[size],
          fullWidth && 'w-full',
          dim && 'opacity-30 hover:opacity-100',
          selected && 'bg-accent/10 hover:bg-accent/15',
          className,
        )}
        {...props}
      />
    );
  },
);

Button.displayName = 'Button';

export { Button, buttonVariants };
