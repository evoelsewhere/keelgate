/**
 * Stable public barrel for @keelgate/utils.
 *
 * All app code should import from '@keelgate/utils' rather than from a specific
 * sub-module. This lets us reorganise within utils/ without touching call sites.
 *
 *   import { fmtDate, fmtCost } from '@keelgate/utils';
 */
export * from './format';
export * from './principal';
