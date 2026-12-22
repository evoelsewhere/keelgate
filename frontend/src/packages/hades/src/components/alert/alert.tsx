import * as React from 'react';
import { cn } from '../../utils';

// ── Types ─────────────────────────────────────────────────────────────────────

type AlertVariant = 'error' | 'warning' | 'info';

const DOT_CLASSES: Record<AlertVariant, string> = {
  error: 'bg-status-error',
  warning: 'bg-status-degraded',
  info: 'bg-accent',
};

// ── Props ─────────────────────────────────────────────────────────────────────

export interface AlertProps {
  /**
   * Visual intent of the alert, carried by the dot alone.
   *
   * - `error`   — `status-error` dot. Use for validation errors and failures.
   * - `warning` — `status-degraded` dot. Use for degraded-state notices.
   * - `info`    — accent dot. Use for neutral informational callouts.
   *
   * Default: `'info'`
   */
  variant?: AlertVariant;
  children?: React.ReactNode;
  /** @internal Used for internal Hades composition via cn(). */
  className?: string;
  id?: string;
  role?: React.AriaRole;
  'aria-label'?: string;
  'aria-live'?: 'off' | 'assertive' | 'polite';
}

// ── Component ─────────────────────────────────────────────────────────────────

/**
 * Alert
 *
 * A compact inline callout for errors, warnings, and informational notices.
 * The surface is neutral and a small status dot carries the intent (DESIGN.md:
 * status colours are dots, never fills). An alert that brings its own `Icon`
 * shows the icon in place of the dot; an icon inside a button does not count.
 *
 * ```tsx
 * <Alert variant="error">
 *   <Text size="caption">Something went wrong.</Text>
 * </Alert>
 *
 * <Alert variant="warning">
 *   <Icon name="triangle-alert" color="status-degraded" />
 *   <Text size="caption">Weights must sum to 100%.</Text>
 * </Alert>
 * ```
 */
const Alert = React.forwardRef<HTMLDivElement, AlertProps>(
  ({ variant = 'info', className, children, role = 'alert', ...props }, ref) => {
    return (
      <div
        ref={ref}
        role={role}
        data-slot="alert"
        data-variant={variant}
        className={cn(
          'flex items-start gap-2 rounded-lg px-4 py-3',
          'bg-foreground/[0.03] shadow-[inset_0_0_0_1px_var(--color-border-subtle)]',
          '[&:has([data-slot=icon-wrapper]:not(button_*))>[data-slot=alert-dot]]:hidden',
          className,
        )}
        {...props}
      >
        <span
          aria-hidden="true"
          data-slot="alert-dot"
          className={cn('mt-1.5 size-2 shrink-0 rounded-full', DOT_CLASSES[variant])}
        />
        {children}
      </div>
    );
  },
);

Alert.displayName = 'Alert';

export { Alert };
