'use client';

/** @tier 3 — model-gateway/analytics/principals/[id]-scoped. Admin drill-down view. */

import Link from 'next/link';
import { Badge, Button, Icon, Stack, EmptyState } from '@keelgate/hades';
import { PageHeader } from '@keelgate/components';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { agentNameFromPrincipalId } from '@keelgate/utils';
import { usePrincipalAnalytics } from '../../../../_hooks/use-principal-analytics';
import { AnalyticsDashboard } from '../../../../_components/analytics/analytics-dashboard';
import type { AnalyticsResponse } from '../../../../_types';

interface PrincipalUsageViewProps {
  principalId: string;
  displayName: string | null;
  email: string | null;
  initialData: AnalyticsResponse | null;
  initialError: string | null;
  // True when principalId resolved to neither a known identity nor any
  // inference_usage activity — see the notFound heuristic in page.tsx.
  // Renders a dedicated not-found state instead of an all-zero dashboard, so
  // a bogus/guessed URL can't produce something that looks like a real
  // (if quiet) usage report.
  notFound: boolean;
}

function BackToCallersLink() {
  return (
    <Stack direction="horizontal">
      <Button variant="ghost" size="sm" responsiveSize="lg" asChild>
        <Link href={`${APP_ROUTES.modelGateway.analytics}?tab=principals`}>
          <Icon name="arrow-left" size="xs" />
          Callers
        </Link>
      </Button>
    </Stack>
  );
}

export function PrincipalUsageView({
  principalId,
  displayName,
  email,
  initialData,
  initialError,
  notFound,
}: PrincipalUsageViewProps) {
  const { data, status, error, days, granularity, setDays, setGranularity, refresh } =
    usePrincipalAnalytics(principalId, initialData, initialError, undefined);

  if (notFound) {
    return (
      <Stack gap="comfortable">
        <BackToCallersLink />
        <EmptyState
          page
          icon="search-x"
          title="Principal not found"
          description={`No user or usage activity was found for "${principalId}". It may not exist, or may belong to a different tenant.`}
          action={
            <Button asChild>
              <Link href={`${APP_ROUTES.modelGateway.analytics}?tab=principals`}>
                Back to Analytics
              </Link>
            </Button>
          }
        />
      </Stack>
    );
  }

  // An identity is a person's; an agent is known by its principal id. Anything else has no type.
  const person = displayName !== null || email !== null;
  const agent = person ? undefined : agentNameFromPrincipalId(principalId);
  const name = displayName || email || agent || principalId;
  const type = person ? 'User' : agent !== undefined ? 'Agent' : null;

  return (
    <Stack gap="comfortable">
      <BackToCallersLink />

      <PageHeader
        title={name}
        {...(type !== null && { status: <Badge variant="outline">{type}</Badge> })}
        facts={[
          ...(displayName !== null && email !== null ? [{ label: 'Email', value: email }] : []),
          { label: 'Principal ID', value: principalId, mono: true, copy: principalId },
        ]}
      />

      <AnalyticsDashboard
        key={principalId}
        data={data}
        status={status}
        error={error}
        days={days}
        granularity={granularity}
        periodPrefKey="analytics.defaultPeriod"
        onSetDays={setDays}
        onSetGranularity={setGranularity}
        onRetry={() => void refresh()}
      />
    </Stack>
  );
}
