'use client';

import Link from 'next/link';
import {
  Button,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  Icon,
  NativeSelect,
  Progress,
  Separator,
  Stack,
  Text,
} from '@keelgate/hades';
import { PageHeader } from '@keelgate/components';
import type { PAT } from '@keelgate/shared/api';
import { fmtUsd } from '@keelgate/utils';
import { useAnalyticsMeContext } from '../../_context/analytics-context';
import { AnalyticsDashboard } from '../../_components/analytics/analytics-dashboard';
import { StatusLabel } from '../../_components/analytics/status-label';
import { StatusNotice } from '../../_components/analytics/status-notice';
import type { BudgetCeilingStatus, BudgetStatus } from '../../_types';
import { StartedForMe } from './started-for-me';

interface MyUsageTabProps {
  pats: PAT[];
  initialBudget: BudgetStatus | null;
}

// ceilingLabel names one spending ceiling for the banner.
function ceilingLabel(c: BudgetCeilingStatus): string {
  switch (c.scope) {
    case 'role_pool':
      return `Team pool (${c.id}), ${c.window}`;
    case 'tenant':
      return `Tenant cap, ${c.window}`;
    case 'run':
      return 'Current run';
    default:
      return c.window === 'weekly' ? 'Weekly budget' : 'Monthly budget';
  }
}

/** Spend as a share of the limit at which a ceiling counts as near. */
const NEAR_LIMIT = 80;

function CeilingBar({ ceiling }: { ceiling: BudgetCeilingStatus }) {
  const pct = ceiling.limit_usd > 0 ? (ceiling.spend_usd / ceiling.limit_usd) * 100 : 0;
  const label = ceilingLabel(ceiling);

  return (
    <Stack gap="snug" minWidth="none">
      <Stack
        direction={{ base: 'vertical', sm: 'horizontal' }}
        align="start"
        justify="between"
        gap="tight"
      >
        <Stack minWidth="none">
          <Text size="supporting" color="muted" truncate title={label}>
            {label}
          </Text>
        </Stack>
        <Stack shrink>
          <Text size="supporting" color="foreground" mono tabular>
            {fmtUsd(ceiling.spend_usd)} / {fmtUsd(ceiling.limit_usd)}
          </Text>
        </Stack>
      </Stack>
      <Progress
        value={ceiling.spend_usd}
        max={ceiling.limit_usd}
        label={`${label} utilisation`}
        showValue
      />
      {ceiling.reached ? (
        <StatusLabel status="error">Limit reached</StatusLabel>
      ) : pct >= NEAR_LIMIT ? (
        <StatusLabel status="degraded">Near the limit</StatusLabel>
      ) : null}
    </Stack>
  );
}

function BudgetBanner({ budget }: { budget: BudgetStatus }) {
  if (!budget.has_limit) return null;

  // One bar per applicable ceiling; fall back to the legacy monthly fields
  // when the ceilings list is absent.
  const ceilings: BudgetCeilingStatus[] =
    budget.ceilings && budget.ceilings.length > 0
      ? budget.ceilings
      : [
          {
            scope: 'principal',
            id: '',
            window: 'monthly',
            limit_usd: budget.monthly_budget_usd,
            spend_usd: budget.current_spend_usd,
            reached: budget.spend_limit_reached,
          },
        ];

  return (
    <Stack gap="snug">
      {budget.spend_limit_reached && (
        <StatusNotice tone="error">
          A budget ceiling has been reached. Inference requests are blocked until the period resets
          or the limit is raised.
        </StatusNotice>
      )}
      <Card column>
        <CardHeader compact icon={<Icon name="dollar-sign" />}>
          <CardTitle>Budget</CardTitle>
        </CardHeader>
        <CardContent>
          <Stack gap="cozy" minWidth="none">
            {ceilings.map((c, i) => (
              <Stack key={`${c.scope}:${c.id}:${c.window}`} gap="cozy">
                {i > 0 && <Separator />}
                <CeilingBar ceiling={c} />
              </Stack>
            ))}
          </Stack>
        </CardContent>
      </Card>
    </Stack>
  );
}

export function MyUsageTab({ pats, initialBudget }: MyUsageTabProps) {
  const { data, status, error, days, granularity, tokenId, setDays, setGranularity, setTokenId } =
    useAnalyticsMeContext();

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
        <Link href="/model-gateway/keys">
          <Icon name="key" size="2xs" />
          No API keys yet
        </Link>
      </Button>
    );

  return (
    <Stack gap="comfortable">
      <PageHeader
        title="My Usage"
        description="Your personal inference activity: spend against budget, tokens, and request volume."
      />
      {initialBudget && <BudgetBanner budget={initialBudget} />}
      <StartedForMe days={days} />
      <AnalyticsDashboard
        data={data}
        status={status}
        error={error}
        days={days}
        granularity={granularity}
        periodPrefKey="myUsage.defaultPeriod"
        onSetDays={setDays}
        onSetGranularity={setGranularity}
        filterSlot={filterSlot}
      />
    </Stack>
  );
}
