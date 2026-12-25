'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { Anchor, Button, Icon, NativeSelect, Stack } from '@keelgate/hades';
import type { Metric } from '@keelgate/hades';
import { PageHeader } from '@keelgate/components';
import type { PAT } from '@keelgate/shared/api';
import { APP_ROUTES } from '@keelgate/lib/routing';
import { useAnalyticsMeContext } from '../../_context/analytics-context';
import { AnalyticsDashboard } from '../../_components/analytics/analytics-dashboard';
import type { BudgetStatus } from '../../_types';
import { BlockedNotice, BudgetCard, LimitsNotLoaded } from './budget-section';
import { useStartedRuns } from './use-started-runs';

interface MyUsageTabProps {
  pats: PAT[];
  /** Null when it could not be read, which is not the same as a person without a limit. */
  initialBudget: BudgetStatus | null;
}

/** The runs the figure counts, without its period. */
const MY_RUNS = `${APP_ROUTES.runs}?mine=true`;

export function MyUsageTab({ pats, initialBudget }: MyUsageTabProps) {
  const {
    data,
    status,
    error,
    days,
    granularity,
    tokenId,
    setDays,
    setGranularity,
    setTokenId,
    refresh,
  } = useAnalyticsMeContext();
  const runs = useStartedRuns(days);
  const router = useRouter();

  // The person's own strip: the runs they started take the place of latency.
  const figures = (usage: Metric[]): Metric[] => [
    ...usage.filter((m) => m.id !== 'latency'),
    {
      id: 'runs',
      label: 'Runs you started',
      value: runs,
      hint: (
        <Anchor asChild>
          <Link href={MY_RUNS}>Open runs</Link>
        </Anchor>
      ),
    },
  ];

  const filterSlot =
    pats.length > 0 ? (
      <Stack minWidth="form-field-sm" maxWidth={{ base: 'full', md: 'form-field' }}>
        <NativeSelect
          value={tokenId ?? ''}
          onChange={(e) => setTokenId(e.target.value || null)}
          aria-label="Filter by API key"
        >
          <option value="">All API keys</option>
          {pats.map((pat) => (
            <option key={pat.id} value={pat.id}>
              {pat.name}
            </option>
          ))}
        </NativeSelect>
      </Stack>
    ) : (
      <Button asChild variant="outline" size="sm" responsiveSize="lg">
        <Link href={APP_ROUTES.modelGateway.keys}>
          <Icon name="key" size="2xs" />
          No API keys yet
        </Link>
      </Button>
    );

  return (
    <Stack gap="comfortable">
      <PageHeader
        title="My usage"
        description="What you and the agents you start use, and how much of your budget is left."
      />
      {initialBudget ? (
        <>
          <BlockedNotice budget={initialBudget} />
          <BudgetCard budget={initialBudget} />
        </>
      ) : (
        <LimitsNotLoaded onRetry={() => router.refresh()} />
      )}
      <AnalyticsDashboard
        data={data}
        status={status}
        error={error}
        days={days}
        granularity={granularity}
        periodPrefKey="myUsage.defaultPeriod"
        onSetDays={setDays}
        onSetGranularity={setGranularity}
        onRetry={() => void refresh()}
        filterSlot={filterSlot}
        figures={figures}
      />
    </Stack>
  );
}
