/**
 * @tier 3 — my-usage-scoped. The budget limits that apply to the person: first what is blocked,
 * then one row per limit with what is spent of it. The dashboard shows the nearest limit with it.
 */
import {
  Button,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  Progress,
  Stack,
  Text,
} from '@keelgate/hades';
import { fmtUsd } from '@keelgate/utils';
import { StatusLabel } from '../../_components/analytics/status-label';
import { StatusNotice } from '../../_components/analytics/status-notice';
import type { BudgetCeilingStatus, BudgetStatus } from '../../_types';

/** Spend as a share of the limit at which a limit counts as near. */
const NEAR_LIMIT = 0.8;

function limitName(c: BudgetCeilingStatus): string {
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

/** One entry per limit; the monthly fields stand in when the gateway sends no list. */
function limitsOf(budget: BudgetStatus): BudgetCeilingStatus[] {
  if (budget.ceilings && budget.ceilings.length > 0) return budget.ceilings;
  return [
    {
      scope: 'principal',
      id: '',
      window: 'monthly',
      limit_usd: budget.monthly_budget_usd,
      spend_usd: budget.current_spend_usd,
      reached: budget.spend_limit_reached,
    },
  ];
}

/**
 * The limit that is reached, or else the one closest to it, and how many apply. Null when none is
 * described: none applies, or the gateway names no amount.
 */
export function nearestLimit(
  budget: BudgetStatus,
): { limit: BudgetCeilingStatus; count: number } | null {
  if (!budget.has_limit) return null;
  const limits = limitsOf(budget).filter((l) => l.limit_usd > 0 || l.reached);
  const used = (l: BudgetCeilingStatus) => (l.reached ? Infinity : l.spend_usd / l.limit_usd);
  const [first, ...rest] = limits;
  if (first === undefined) return null;
  return {
    limit: rest.reduce((near, l) => (used(l) > used(near) ? l : near), first),
    count: limits.length,
  };
}

/** The gateway sends no reset time, so the notice names the window that has to end. */
function blockedText(limit: BudgetCeilingStatus): string {
  const until =
    limit.window === 'run'
      ? 'the run ends'
      : `the ${limit.window === 'weekly' ? 'week' : 'month'} resets`;
  const name = {
    principal: limit.window === 'weekly' ? 'weekly budget' : 'monthly budget',
    role_pool: `team pool (${limit.id})`,
    tenant: 'tenant cap',
    run: 'run budget',
  }[limit.scope];
  return `Requests are blocked until ${until}. The ${name} is used up.`;
}

export function BlockedNotice({ budget }: { budget: BudgetStatus }) {
  if (!budget.has_limit || !budget.spend_limit_reached) return null;
  const limits = limitsOf(budget);
  const reached = limits.find((l) => l.reached);
  return (
    <StatusNotice tone="error">
      {reached === undefined
        ? 'Requests are blocked. A budget limit is used up.'
        : blockedText(reached)}
    </StatusNotice>
  );
}

/** The gateway could not read the limits: saying nothing would read as "none applies". */
export function LimitsNotLoaded({ onRetry }: { onRetry: () => void }) {
  return (
    <StatusNotice tone="warning">
      <Stack direction="horizontal" align="start" justify="between" gap="snug" wrap>
        <Text size="supporting" color="muted">
          Your spending limits did not load. One may still apply to you.
        </Text>
        <Button variant="outline" size="sm" onClick={onRetry}>
          Try again
        </Button>
      </Stack>
    </StatusNotice>
  );
}

export function LimitRow({ limit }: { limit: BudgetCeilingStatus }) {
  const name = limitName(limit);
  const near = limit.limit_usd > 0 && limit.spend_usd / limit.limit_usd >= NEAR_LIMIT;
  return (
    <Stack gap="tight" minWidth="none">
      <Stack direction="horizontal" justify="between" gap="snug" wrap>
        <Text size="supporting" color="muted">
          {name}
        </Text>
        <Text size="supporting" mono tabular>
          {fmtUsd(limit.spend_usd)} of {fmtUsd(limit.limit_usd)}
        </Text>
      </Stack>
      <Progress value={limit.spend_usd} max={limit.limit_usd} label={`${name} used`} />
      {limit.reached ? (
        <StatusLabel status="error">Limit reached</StatusLabel>
      ) : near ? (
        <StatusLabel status="degraded">Near the limit</StatusLabel>
      ) : null}
    </Stack>
  );
}

export function BudgetCard({ budget }: { budget: BudgetStatus }) {
  if (!budget.has_limit) return null;
  return (
    <Card column>
      <CardHeader compact>
        <CardTitle>Budget</CardTitle>
      </CardHeader>
      <CardContent>
        <Stack gap="comfortable" minWidth="none">
          {limitsOf(budget).map((limit) => (
            <LimitRow key={`${limit.scope}:${limit.id}:${limit.window}`} limit={limit} />
          ))}
        </Stack>
      </CardContent>
    </Card>
  );
}
