'use client';

/**
 * @tier 3 — dashboard-scoped. The widgets about money: spend over time, by agent and by model, each
 * agent's budget, and the person's own usage.
 */

import { Bar, BarChart, CartesianGrid, Tooltip, XAxis, YAxis } from 'recharts';
import {
  ChartContainer,
  ChartTooltipContent,
  FactList,
  List,
  Progress,
  Stack,
  Text,
} from '@keelgate/hades';
import { AgentAvatar } from '@keelgate/components';
import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import { fmtTokens, fmtUsd } from '@keelgate/utils';
import type { AgentInsightsResponse, AgentType } from '@keelgate/shared/api';
import { AgentBudgets } from '../../agents/_components/agents-spend-card';
import { toBudgetRows, trendLabel } from '../../agents/_lib/insights';
import {
  PERIOD_TEXT,
  budgetTone,
  groupTail,
  spendChange,
  usedShare,
} from '../../agents/_lib/spend';
import { fmtSpend, fmtUsdAxis } from '../../model-gateway/_components/analytics/chart-format';
import type { AnalyticsResponse, BudgetStatus } from '../../model-gateway/_types';
import type { DashboardPeriod } from '../../_preferences/preferences.schema';
import { usageDays } from '../_lib/widgets';
import { useResource } from '../_hooks/use-resource';
import { Loaded, RankRow, WidgetEmpty } from './widget-parts';

const CHART_CONFIG = { cost: { label: 'Spend', color: 'var(--block-viz-1)' } };
const TICK = { fill: 'var(--color-muted)', fontSize: 11 };

/** "$132.40, up 18% on the previous 7 days" */
function SpendTotal({
  insights,
  period,
}: {
  insights: AgentInsightsResponse;
  period: DashboardPeriod;
}) {
  const change = spendChange(insights.total_cost_usd, insights.previous_total_usd);
  const { previous } = PERIOD_TEXT[period];
  return (
    <Stack direction="horizontal" align="baseline" gap="snug" wrap>
      <Text size="lead" weight="strong" tabular>
        {fmtSpend(insights.total_cost_usd)}
      </Text>
      <Text size="caption" color="muted">
        {change === null
          ? `nothing to compare with in the ${previous}`
          : change === 0
            ? `the same as the ${previous}`
            : `${change > 0 ? 'up' : 'down'} ${Math.abs(change)}% on the ${previous}`}
      </Text>
    </Stack>
  );
}

const NO_SPEND = 'Nothing was spent in this period';

export function SpendWidget({ period }: { period: DashboardPeriod }) {
  return (
    <Loaded<AgentInsightsResponse> url={ApiRoute.agentInsights.window(period)} what="Spend">
      {(insights) => {
        if (insights.total_cost_usd === 0) return <WidgetEmpty>{NO_SPEND}</WidgetEmpty>;
        const data = insights.trend.map((p) => ({ start: p.start, cost: p.cost_usd }));
        const labels = new Map(
          insights.trend.map((p) => [p.start, trendLabel(period, p, insights.time_zone)]),
        );
        const labelOf = (start: string) => labels.get(start) ?? '';
        return (
          <Stack gap="comfortable" align="stretch">
            <SpendTotal insights={insights} period={period} />
            <ChartContainer
              config={CHART_CONFIG}
              height={200}
              role="img"
              aria-label={`Spend over the ${PERIOD_TEXT[period].text}, ${fmtSpend(insights.total_cost_usd)} in all`}
            >
              <BarChart data={data} margin={{ top: 4, right: 0, bottom: 0, left: 0 }}>
                <CartesianGrid stroke="var(--color-border-subtle)" vertical={false} />
                {/* Keyed by the start, as two buckets may share a label. */}
                <XAxis
                  dataKey="start"
                  tickFormatter={labelOf}
                  tick={TICK}
                  tickLine={false}
                  axisLine={false}
                  minTickGap={16}
                />
                <YAxis
                  tick={TICK}
                  tickLine={false}
                  axisLine={false}
                  tickFormatter={(n) => fmtUsdAxis(Number(n))}
                  width={48}
                />
                <Tooltip
                  cursor={{ fill: 'var(--color-border-subtle)' }}
                  content={
                    <ChartTooltipContent
                      formatter={(v) => fmtSpend(Number(v))}
                      labelFormatter={labelOf}
                    />
                  }
                />
                <Bar
                  dataKey="cost"
                  fill="var(--color-cost)"
                  radius={[2, 2, 0, 0]}
                  maxBarSize={28}
                  isAnimationActive={false}
                />
              </BarChart>
            </ChartContainer>
          </Stack>
        );
      }}
    </Loaded>
  );
}

/** The agents' names by slug. Until they are read, and for a deleted agent, the slug stands in. */
function useAgentNames(): (slug: string) => string {
  const { resource } = useResource<{ data: AgentType[] }>(ApiRoute.agentTypes.list());
  const agents = resource.status === 'ready' ? resource.data.data : [];
  const names = new Map(agents.map((a) => [a.slug, a.name]));
  return (slug) => names.get(slug) ?? slug;
}

/** Largest first, with what does not fit in one row. */
const ranked = (rows: { name: string; cost: number }[]) =>
  groupTail(rows.filter((r) => r.cost > 0).sort((a, b) => b.cost - a.cost));

export function SpendAgentsWidget({ period }: { period: DashboardPeriod }) {
  const nameOf = useAgentNames();
  return (
    <Loaded<AgentInsightsResponse>
      url={ApiRoute.agentInsights.window(period)}
      what="Spend by agent"
    >
      {({ usage }) => {
        const slugs = new Set(usage.map((u) => u.agent_slug));
        const rows = ranked(usage.map((u) => ({ name: u.agent_slug, cost: u.estimated_cost_usd })));
        if (rows.length === 0) return <WidgetEmpty>{NO_SPEND}</WidgetEmpty>;
        const top = Math.max(...rows.map((r) => r.cost));
        return (
          <List>
            {rows.map((r) => (
              <RankRow
                key={r.name}
                leading={
                  // The row that holds the rest is no agent.
                  slugs.has(r.name) ? (
                    <AgentAvatar slug={r.name} size={20} />
                  ) : (
                    <Stack style={{ width: 20 }} />
                  )
                }
                name={slugs.has(r.name) ? nameOf(r.name) : r.name}
                value={fmtSpend(r.cost)}
                share={r.cost / top}
              />
            ))}
          </List>
        );
      }}
    </Loaded>
  );
}

export function SpendModelsWidget({ period }: { period: DashboardPeriod }) {
  return (
    <Loaded<AgentInsightsResponse>
      url={ApiRoute.agentInsights.window(period)}
      what="Spend by model"
    >
      {({ models }) => {
        const rows = ranked(models.map((m) => ({ name: m.model_id, cost: m.estimated_cost_usd })));
        if (rows.length === 0) return <WidgetEmpty>{NO_SPEND}</WidgetEmpty>;
        const top = Math.max(...rows.map((r) => r.cost));
        return (
          <List>
            {rows.map((r) => (
              <RankRow key={r.name} name={r.name} value={fmtSpend(r.cost)} share={r.cost / top} />
            ))}
          </List>
        );
      }}
    </Loaded>
  );
}

export function BudgetsWidget({ period }: { period: DashboardPeriod }) {
  const nameOf = useAgentNames();
  return (
    <Loaded<AgentInsightsResponse> url={ApiRoute.agentInsights.window(period)} what="Agent budgets">
      {({ budgets }) => {
        // The figures arrive without budgets when the policy they are in could not be read.
        if (budgets === undefined) return <WidgetEmpty>The budgets could not be read</WidgetEmpty>;
        const rows = toBudgetRows(
          budgets,
          budgets.map((b) => ({ slug: b.agent_slug, name: nameOf(b.agent_slug) })),
        );
        return rows.length === 0 ? (
          <WidgetEmpty>No agent has a budget</WidgetEmpty>
        ) : (
          <AgentBudgets rows={rows} />
        );
      }}
    </Loaded>
  );
}

export function MyUsageWidget({ period }: { period: DashboardPeriod }) {
  const budget = useResource<BudgetStatus>(ApiRoute.usageBudget.GET()).resource;
  const limit =
    budget.status === 'ready' && budget.data.has_limit && budget.data.monthly_budget_usd > 0
      ? budget.data
      : null;
  const used = limit
    ? Math.round(usedShare(limit.current_spend_usd, limit.monthly_budget_usd) * 100)
    : 0;
  return (
    <Loaded<AnalyticsResponse>
      url={ApiRoute.analyticsMe.GET({ days: usageDays(period) })}
      what="Your usage"
    >
      {({ kpis }) => (
        <Stack gap="comfortable" align="stretch">
          <FactList
            facts={[
              { label: 'Spend', value: fmtSpend(kpis.estimated_cost_usd) },
              { label: 'Requests', value: kpis.total_requests.toLocaleString('en-US') },
              { label: 'Tokens', value: fmtTokens(kpis.total_tokens) },
            ]}
          />
          {limit ? (
            <Stack gap="snug" align="stretch">
              <Text size="caption" color="muted">
                {`${fmtUsd(limit.current_spend_usd)} of ${fmtUsd(limit.monthly_budget_usd)} this month`}
              </Text>
              <Progress
                value={Math.min(used, 100)}
                label="Monthly limit used"
                variant={budgetTone(used) === 'healthy' ? 'default' : budgetTone(used)}
                size="sm"
              />
            </Stack>
          ) : (
            <Text size="caption" color="muted">
              {budget.status === 'failed'
                ? 'Your monthly limit did not load.'
                : budget.status === 'loading'
                  ? 'Reading your monthly limit…'
                  : 'You have no monthly limit.'}
            </Text>
          )}
        </Stack>
      )}
    </Loaded>
  );
}
