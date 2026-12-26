'use client';

/** @tier 3: factories-scoped. The figures above the list of factories. */

import { MetricStrip, Stack, Text, type Metric } from '@keelgate/hades';
import { fmtUsd, plural } from '@keelgate/utils';
import { orMore } from '../_lib/factory-words';
import { totalsOf, type FactoryRow } from '../_lib/factory-rows';

export function FactoriesFigures({ rows }: { rows: FactoryRow[] }) {
  const totals = totalsOf(rows);
  const known = totals.loading + totals.missing < rows.length;
  // Sums that leave a factory out say so, whatever else there is to say.
  const partial =
    totals.loading > 0
      ? 'loading'
      : totals.missing > 0
        ? known
          ? `without ${plural(totals.missing, 'factory', 'factories')}`
          : 'unavailable'
        : null;
  const figure = (value: string) => (known ? value : '–');
  const agents = rows.reduce((n, r) => n + r.agents.length, 0);
  const triggers = rows.reduce((n, r) => n + r.triggers, 0);
  const metrics: Metric[] = [
    {
      id: 'factories',
      label: 'Factories',
      value: rows.length,
      hint: `${plural(agents, 'agent', 'agents')}, ${plural(triggers, 'trigger', 'triggers')}`,
    },
    {
      id: 'work',
      label: 'Tickets in work',
      value: figure(String(totals.inWork)),
      hint:
        partial ??
        (totals.waiting > 0
          ? `${totals.waiting} ${totals.waiting === 1 ? 'waits' : 'wait'} for a reply`
          : 'none waits for a reply'),
      ...(totals.waiting > 0 && !partial && { tone: 'degraded' as const }),
    },
    {
      id: 'runs',
      label: 'Runs',
      value: figure(orMore(totals.runs, totals.capped)),
      hint:
        partial ??
        (totals.sentBack > 0
          ? `work sent back ${plural(totals.sentBack, 'time', 'times')}`
          : 'nothing was sent back'),
    },
    {
      id: 'spend',
      label: 'Spend',
      value: figure(`${fmtUsd(totals.cost)}${totals.capped ? '+' : ''}`),
      hint:
        partial ?? (totals.runs > 0 ? `${fmtUsd(totals.cost / totals.runs)} a run` : 'no runs yet'),
    },
  ];
  return (
    <Stack gap="snug">
      <Text size="supporting" weight="emphasis">
        Last 7 days
      </Text>
      <MetricStrip aria-label="Factory figures" metrics={metrics} />
    </Stack>
  );
}
