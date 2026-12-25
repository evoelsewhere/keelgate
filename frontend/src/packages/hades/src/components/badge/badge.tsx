import * as React from 'react';
import { Slot, Slottable } from '@radix-ui/react-slot';
import { cva, type VariantProps } from 'class-variance-authority';
import { cn } from '../../utils';
import { TOUCH_MARGIN_Y } from '../../touch-target';

/**
 * Badge variants — structural, status signals, and provider/strategy identity.
 *
 * Status variants map 1-to-1 to the `--color-status-*` design tokens so that
 * a badge's colour is always semantically meaningful in the context of keelgate's
 * agent-state model (healthy / degraded / error / idle / pending).
 *
 * Provider variants use `--color-provider-*` brand identity tokens.
 * Strategy variants use `--color-strategy-*` tokens.
 * The `elevated` variant uses surface/border tokens for neutral filled chips.
 *
 * Size variants:
 *   sm — compact chip for toolbars, input bars, and inline metadata
 *   md — standard badge (default)
 *   lg — larger pill for role chips and prominent inline labels
 *
 * Shape variants:
 *   default — rounded-md (standard rectangular badge)
 *   pill    — rounded-full (softer shape for status pills and role chips)
 */
const badgeVariants = cva(
  [
    'inline-flex items-center',
    'leading-none',
    'whitespace-nowrap select-none',
    'transition-colors duration-150',
  ],
  {
    variants: {
      variant: {
        /** Default — a neutral label with no status meaning */
        default: 'bg-foreground/[0.05] text-foreground border border-transparent font-medium',

        /** Secondary — neutral surface */
        secondary: 'bg-foreground/[0.05] text-muted border border-transparent font-medium',

        /**
         * Outline — transparent with a hairline border and full-weight text.
         * Use for neutral labels that need clear delineation.
         */
        outline: 'bg-transparent text-foreground border border-border-subtle font-medium',

        /**
         * Elevated — surface-elevated background with a subtle border.
         * Use for neutral filled chips (scope labels, service names, role names)
         * where the background provides gentle visual separation without colour.
         *
         * ```tsx
         * <Badge variant="elevated" size="sm" mono>resource:read</Badge>
         * ```
         */
        elevated: 'bg-foreground/[0.05] text-foreground border border-transparent font-normal',

        /**
         * Dim — transparent with a subtle border and muted text at normal weight.
         * Use for low-emphasis metadata chips such as model selectors, keyboard
         * hints, and toolbar annotations that should not compete with primary UI.
         *
         * ```tsx
         * <Badge variant="dim" size="sm">keelgate-3-turbo</Badge>
         * ```
         */
        dim: 'bg-transparent text-subtle border border-border-subtle font-normal',

        /** Destructive — error intent, carried by the dot */
        destructive: 'bg-foreground/[0.05] text-foreground border border-transparent font-medium',

        /**
         * Muted — for inactive / disabled states.
         * Use when an entity is present but not operational (e.g. a disabled
         * route, an inactive model). Pairs with `dot` and `shape="pill"`.
         *
         * ```tsx
         * <Badge variant="muted" shape="pill" dot>Disabled</Badge>
         * ```
         */
        muted: 'bg-foreground/[0.05] text-muted border border-transparent font-medium',

        /* ── Status variants (agent operational states) ──
         * The chip is neutral and always draws a dot in the status colour (DESIGN.md: status
         * colours are dots, never fills), so a table full of failures does not turn red. */

        /** Agent is operating normally */
        healthy: 'bg-foreground/[0.05] text-foreground border border-transparent font-medium',

        /** Agent is running but degraded */
        degraded: 'bg-foreground/[0.05] text-foreground border border-transparent font-medium',

        /** Agent has encountered an error */
        error: 'bg-foreground/[0.05] text-foreground border border-transparent font-medium',

        /** Agent is inactive / not scheduled */
        idle: 'bg-foreground/[0.05] text-foreground border border-transparent font-medium',

        /** Agent is starting up or awaiting a decision */
        pending: 'bg-foreground/[0.05] text-foreground border border-transparent font-medium',

        /* ── Provider identity variants: neutral chips whose dot is the provider's colour ── */

        /**
         * AWS Bedrock — uses the `--color-provider-bedrock` token (AWS Orange).
         * For use in ProviderBadge and anywhere AWS Bedrock is identified visually.
         */
        'provider-bedrock':
          'bg-foreground/[0.05] text-foreground border border-transparent font-medium',

        /**
         * Google Vertex AI — uses the `--color-provider-vertexai` token (Google Blue).
         */
        'provider-vertexai':
          'bg-foreground/[0.05] text-foreground border border-transparent font-medium',

        /**
         * Azure OpenAI — uses the `--color-provider-azure` token (Azure Blue).
         */
        'provider-azure':
          'bg-foreground/[0.05] text-foreground border border-transparent font-medium',

        /* ── Strategy identity variants ── */

        /**
         * Weighted split strategy — uses the `--color-strategy-weighted` token (purple).
         */
        'strategy-weighted':
          'bg-foreground/[0.05] text-foreground border border-transparent font-medium',

        /* ── Semantic role variants ── */

        /**
         * Reserved — for elevated/privileged roles such as `platform-admin`. Neutral, with the
         * full-strength border so the chip reads as "special" beside a plain one.
         *
         * ```tsx
         * <Badge variant="reserved" shape="pill" size="lg" mono>platform-admin</Badge>
         * ```
         */
        reserved: 'bg-surface text-foreground border border-border font-medium',
      },

      size: {
        /**
         * Compact chip — `text-xs`, `px-1.5 py-px`, reduced height.
         * Use for inline toolbar chips, model selectors, keyboard hint pills,
         * and anywhere a standard badge would feel too large relative to its
         * surrounding text.
         *
         * ```tsx
         * <Badge variant="dim" size="sm">keelgate-3-turbo</Badge>
         * <Badge variant="secondary" size="sm">⌘ K</Badge>
         * ```
         */
        sm: 'px-1.5 py-px text-xs h-5',

        /**
         * Standard badge — `text-xs`, `px-2 py-0.5`.
         * Use for status indicators, category labels, and version numbers.
         */
        md: 'px-2 py-0.5 text-xs',

        /**
         * Large pill — `text-xs`, `px-2.5 py-1`.
         * Use for role chips, prominent inline labels, and pill-shaped
         * status indicators where more breathing room is appropriate.
         *
         * ```tsx
         * <Badge variant="default" shape="pill" size="lg" mono>platform-admin</Badge>
         * ```
         */
        lg: 'px-2.5 py-1 text-xs',
      },

      /**
       * Shape — controls border-radius.
       *
       * - `default`: `rounded-md` — standard rectangular badge (default).
       * - `sharp`: `rounded-sm` — tighter corners; use for code/scope chips.
       * - `pill`: `rounded-full` — fully rounded; use for status pills and role
       *    chips where a softer shape is appropriate.
       *
       * ```tsx
       * <Badge variant="healthy" shape="pill" dot>Enabled</Badge>
       * <Badge variant="elevated" shape="sharp" size="sm" mono>inference:anthropic:use</Badge>
       * <Badge variant="elevated" shape="pill" size="lg" mono>platform-admin</Badge>
       * ```
       */
      shape: {
        default: 'rounded-md',
        sharp: 'rounded-sm',
        pill: 'rounded-full',
      },

      /**
       * A chip the user can click: a hover tint, a pointer and a focus ring. Pair it with
       * `asChild` on a link or button. It may shrink in a tight row, so a truncating label
       * inside ends with an ellipsis.
       */
      interactive: {
        true: [
          TOUCH_MARGIN_Y,
          'cursor-pointer min-w-0 max-w-full hover:bg-foreground/[0.09] hover:text-foreground focus-visible:outline-none focus-visible:shadow-[0_0_0_2px_var(--color-background),0_0_0_4px_var(--color-accent)]',
        ],
        false: '',
      },

      /** Gap between flex children. Use `none` for tightly packed token chips. */
      gap: {
        default: 'gap-1.5',
        none: 'gap-0',
      },
    },
    defaultVariants: {
      variant: 'default',
      size: 'md',
      shape: 'default',
      gap: 'default',
      interactive: false,
    },
  },
);

type BadgeVariant = NonNullable<VariantProps<typeof badgeVariants>['variant']>;

/** The variants that always draw a dot, and its colour. The dot is where their meaning is. */
const DOT_CLASSES: Partial<Record<BadgeVariant, string>> = {
  destructive: 'bg-status-error',
  healthy: 'bg-status-healthy',
  degraded: 'bg-status-degraded',
  error: 'bg-status-error',
  idle: 'bg-status-idle',
  pending: 'bg-status-pending',
  'provider-bedrock': 'bg-provider-bedrock',
  'provider-vertexai': 'bg-provider-vertexai',
  'provider-azure': 'bg-provider-azure',
  'strategy-weighted': 'bg-strategy-weighted',
};

export interface BadgeProps extends VariantProps<typeof badgeVariants> {
  /**
   * When true, renders a small filled circle before the label, in the label's colour. The
   * status, provider and strategy variants draw their own coloured dot without it.
   */
  dot?: boolean;

  /**
   * When true, renders the badge label in the mono typeface.
   * Use for code identifiers, scope strings, and machine-readable labels.
   *
   * ```tsx
   * <Badge variant="elevated" size="sm" mono>models:read</Badge>
   * ```
   */
  mono?: boolean;

  /**
   * When true, renders the badge's styles onto its only child, a link or a button, instead
   * of a span. Use with `interactive` for a chip that opens something.
   *
   * ```tsx
   * <Badge asChild interactive variant="secondary" size="sm" shape="pill">
   *   <a href="https://github.com/o/r/pull/12">PR #12</a>
   * </Badge>
   * ```
   */
  asChild?: boolean;

  /** @internal className is locked — all styling must go through typed props. */
  className?: never;
  children?: React.ReactNode;
  id?: string;
  role?: React.AriaRole;
  title?: string;
  'aria-label'?: string;
  'aria-hidden'?: boolean | 'true' | 'false';
  'aria-describedby'?: string;
}

/**
 * Badge
 *
 * A compact label for conveying status, category, or metadata. The five status
 * variants (healthy, degraded, error, idle, pending) map directly to keelgate's
 * agent operational state model. Every badge is a neutral chip: a status is the
 * coloured dot before the label, never the fill or the text.
 *
 * Provider variants (provider-bedrock, provider-vertexai, provider-azure) and
 * the strategy-weighted variant use design tokens for brand-identity colouring
 * without any arbitrary hex values.
 *
 * Use `size="sm"` with `variant="dim"` for low-emphasis toolbar chips.
 * Use `shape="pill"` with a status variant for pill-shaped status indicators.
 * Use `variant="elevated"` for neutral filled chips (scope labels, service names).
 * Use `mono` for code identifiers and scope strings.
 *
 * ```tsx
 * <Badge variant="healthy" dot>Healthy</Badge>
 * <Badge variant="pending">Awaiting approval</Badge>
 * <Badge variant="secondary">v1.4.2</Badge>
 * <Badge variant="dim" size="sm">keelgate-3-turbo</Badge>
 * <Badge variant="healthy" shape="pill" dot>Enabled</Badge>
 * <Badge variant="muted"   shape="pill" dot>Disabled</Badge>
 * <Badge variant="elevated" size="sm" mono>models:read</Badge>
 * <Badge variant="provider-bedrock" size="sm">AWS Bedrock</Badge>
 * <Badge variant="strategy-weighted" size="sm">Weighted</Badge>
 * <Badge variant="default" shape="pill" size="lg" mono>platform-admin</Badge>
 * ```
 */
const Badge = React.forwardRef<HTMLSpanElement, BadgeProps>(
  (
    {
      variant,
      size,
      shape,
      gap,
      interactive,
      dot = false,
      mono = false,
      asChild = false,
      children,
      ...props
    },
    ref,
  ) => {
    const Comp = asChild ? Slot : 'span';
    const statusDot = variant ? DOT_CLASSES[variant] : undefined;
    return (
      <Comp
        ref={ref}
        data-slot="badge"
        className={cn(
          badgeVariants({ variant, size, shape, gap, interactive }),
          mono && 'font-mono',
        )}
        {...props}
      >
        {(dot || statusDot) && (
          <span
            aria-hidden="true"
            data-slot="badge-dot"
            className={cn('size-1.5 shrink-0 rounded-full', statusDot ?? 'bg-current opacity-80')}
          />
        )}
        <Slottable>{children}</Slottable>
      </Comp>
    );
  },
);

Badge.displayName = 'Badge';

export { Badge, badgeVariants };
