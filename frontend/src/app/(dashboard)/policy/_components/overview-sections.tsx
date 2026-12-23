'use client';

/**
 * @tier 3 — policy-scoped. The tabs of the Policy page: its overview, and the applications for a
 * person who may read them. The sidebar's pages stay as they are.
 */

import type { ReactNode } from 'react';
import { useSearchParams } from 'next/navigation';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@keelgate/hades';
import { useHasScope } from '../../_components/permissions-provider';

const TAB_PARAM = 'tab';

export function OverviewSections({
  overview,
  applications,
}: {
  overview: ReactNode;
  applications: ReactNode;
}) {
  const mayRead = useHasScope('platform:oauth-clients:read');
  const asked = useSearchParams().get(TAB_PARAM);

  if (!mayRead) return <>{overview}</>;

  const select = (value: string) => {
    const url = new URL(window.location.href);
    if (value === 'applications') url.searchParams.set(TAB_PARAM, value);
    else url.searchParams.delete(TAB_PARAM);
    window.history.replaceState(null, '', `${url.pathname}${url.search}`);
  };

  return (
    <Tabs value={asked === 'applications' ? asked : 'overview'} onValueChange={select}>
      <TabsList>
        <TabsTrigger value="overview">Overview</TabsTrigger>
        <TabsTrigger value="applications">Applications</TabsTrigger>
      </TabsList>
      <TabsContent value="overview">{overview}</TabsContent>
      <TabsContent value="applications">{applications}</TabsContent>
    </Tabs>
  );
}
