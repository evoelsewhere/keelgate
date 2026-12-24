'use client';

/**
 * @tier 3 — policy-scoped. What the Policy address shows: its overview, or the applications for a
 * person who may read them. The top bar goes between the two.
 */

import type { ReactNode } from 'react';
import { useSearchParams } from 'next/navigation';
import { useHasScope } from '../../_components/permissions-provider';

export function OverviewSections({
  overview,
  applications,
}: {
  overview: ReactNode;
  applications: ReactNode;
}) {
  const mayRead = useHasScope('platform:oauth-clients:read');
  const asked = useSearchParams().get('tab');
  return <>{mayRead && asked === 'applications' ? applications : overview}</>;
}
