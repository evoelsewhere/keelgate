/**
 * @tier 2 — App-level shared. Cross-feature; maps keelgate status tokens to a
 * labelled Badge with status dot. Used by agents, triggers, profile and model-gateway.
 * @promote-to-tier-1 if: domain knowledge (KeelgateStatus type, label capitalisation)
 * is removed and a second non-dashboard keelgate surface needs it.
 */
import { Badge } from '@keelgate/hades';

export type KeelgateStatus = 'healthy' | 'degraded' | 'error' | 'idle' | 'pending' | 'unknown';

export interface StatusBadgeProps {
  status: KeelgateStatus;
  /** Override the auto-capitalised default label. */
  label?: string;
}

const DEFAULT_LABELS: Record<KeelgateStatus, string> = {
  healthy: 'Healthy',
  degraded: 'Degraded',
  error: 'Error',
  idle: 'Idle',
  pending: 'Pending',
  unknown: 'Unknown',
};

export function StatusBadge({ status, label }: StatusBadgeProps) {
  const variant = status === 'unknown' ? ('muted' as const) : status;
  return (
    <Badge variant={variant} dot>
      {label ?? DEFAULT_LABELS[status]}
    </Badge>
  );
}
