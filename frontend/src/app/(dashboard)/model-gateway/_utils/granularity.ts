import type { AnalyticsDays, AnalyticsGranularity } from '../_types';

/**
 * The point sizes a period offers: weekly points from 30 days on, since one week is one point,
 * and monthly points for 90 days.
 */
export function granularityOptions(days: AnalyticsDays): AnalyticsGranularity[] {
  if (days >= 90) return ['daily', 'weekly', 'monthly'];
  return days >= 30 ? ['daily', 'weekly'] : ['daily'];
}

/** The chosen point size where the period offers it, else days. */
export function offeredGranularity(
  days: AnalyticsDays,
  chosen: AnalyticsGranularity,
): AnalyticsGranularity {
  return granularityOptions(days).includes(chosen) ? chosen : 'daily';
}
