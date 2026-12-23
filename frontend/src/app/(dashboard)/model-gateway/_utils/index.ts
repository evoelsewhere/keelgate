import type { InferenceUsageStatus } from '../_types';

/**
 * Maps an InferenceUsageStatus value to the Badge variant expected by Hades.
 *
 * - success           → 'healthy'  (green)
 * - policy_denied / auth_error → 'degraded' (yellow) — the request reached the
 *   gateway but was intentionally blocked by policy or auth; not a system fault
 * - everything else   → 'error'    (red) — provider errors, timeouts, routing
 *   failures that indicate an unintended failure
 */
export function getInferenceStatusVariant(
  status: InferenceUsageStatus,
): 'healthy' | 'degraded' | 'error' {
  switch (status) {
    case 'success':
      return 'healthy';
    case 'policy_denied':
    case 'auth_error':
    case 'canceled':
      return 'degraded';
    default:
      return 'error';
  }
}

/** Shown before the browser can say what host it is on, e.g. during SSR. */
export const GATEWAY_BASE_URL_FALLBACK = 'https://api.<your-keelgate-host>';
