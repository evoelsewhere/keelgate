import * as React from 'react';
import { cn } from '../../utils';

// ── Types ─────────────────────────────────────────────────────────────────────

type CalloutVariant = 'info' | 'warning' | 'success' | 'error';

/** Explanatory copy has no status, so `info` has no dot. */
const DOT_CLASSES: Record<Exclude<CalloutVariant, 'info'>, string> = {
  warning: 'bg-status-degraded',
  success: 'bg-status-healthy',
  error: 'bg-status-error',
};

// ── Props ─────────────────────────────────────────────────────────────────────

export interface CalloutProps {
  /**
   * Visual intent of the callout, carried by a status dot on a neutral surface.
   *
   * - `info`    — no dot; use for neutral explanatory copy (default).
   * - `warning` — amber dot; use for degraded-state notices or one-time
   *               warnings (e.g. "copy this key now — it won't be shown again").
   * - `success` — green dot; use for positive results or confirmations.
   * - `error`   — red dot; use for failed operations or denial results.
   */
  variant?: CalloutVariant;
  children: React.ReactNode;
  /** @internal Used for internal Hades composition via cn(). */
  className?: string;
  id?: string;
  'aria-label'?: string;
}

// ── Component ─────────────────────────────────────────────────────────────────

/**
 * Callout
 *
 * A styled informational callout box on a neutral surface; a status dot, never
 * a coloured fill, says when it is a warning, a success or an error. Use for contextual guidance copy placed inline with page
 * content — not for validation errors (use `Alert`) or empty states
 * (use `EmptyState`).
 *
 * ```tsx
 * // Neutral info callout — explaining how a feature works
 * <Callout>
 *   <Text size="caption" color="muted">
 *     Grants apply regardless of how the principal authenticates.
 *   </Text>
 * </Callout>
 *
 * // Warning callout — one-time notice
 * <Callout variant="warning">
 *   <Text size="caption">Copy this key now — it will not be shown again.</Text>
 * </Callout>
 * ```
 */
const Callout = React.forwardRef<HTMLElement, CalloutProps>(
  ({ variant = 'info', className, children, ...props }, ref) => (
    <aside
      ref={ref}
      data-slot="callout"
      data-variant={variant}
      className={cn(
        'relative rounded-lg px-4 py-3',
        'bg-foreground/[0.03] shadow-[inset_0_0_0_1px_var(--color-border-subtle)]',
        variant !== 'info' && 'pl-8',
        className,
      )}
      {...props}
    >
      {variant !== 'info' && (
        <span
          aria-hidden="true"
          data-slot="callout-dot"
          className={cn('absolute left-4 top-4 size-2 rounded-full', DOT_CLASSES[variant])}
        />
      )}
      {children}
    </aside>
  ),
);

Callout.displayName = 'Callout';

export { Callout };
