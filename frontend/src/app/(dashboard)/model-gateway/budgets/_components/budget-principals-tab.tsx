/** @tier 3 — budgets-page-scoped. Promote to src/components/ if a second feature needs this. */
'use client';

import { useMemo, useState } from 'react';
import {
  Badge,
  DataTable,
  EmptyState,
  Grid,
  Icon,
  NativeSelect,
  Progress,
  Stack,
  StatCard,
  StatusDot,
  Text,
} from '@keelgate/hades';
import type { DataTableColumn } from '@keelgate/hades';
import {
  ClampedList,
  LocalTime,
  principalLabel,
  RecordCard,
  RecordList,
  useIsDesktop,
} from '@keelgate/components';
import { fmtUsd, fmtWindowSuffix } from '@keelgate/utils';
import type { BudgetCategoryStatus, BudgetPrincipalRow, BudgetPrincipalsView } from '../../_types';
import { StatusLabel } from '../../_components/analytics/status-label';
import { StatusNotice } from '../../_components/analytics/status-notice';
import { TenantCapCard } from './tenant-cap-card';
import { principalDisplay } from './principal-display';
import { BudgetPrincipalDetailModal } from './budget-principal-detail-modal';
import {
  chipLabel,
  chipStatus,
  chipTitle,
  NEAR_LIMIT_THRESHOLD,
  principalStatus,
  utilisation,
} from './budget-principal-format';
import { TabIntro } from './tab-intro';

// A source is a role or a grant; the pair is what tells two apart.
const sourceKey = (cat: BudgetCategoryStatus) => `${cat.source}:${cat.id}`;

/** Blocked first, then near the limit, then within budget, then no budget. */
function statusRank(p: BudgetPrincipalRow): number {
  return p.spend_limit_reached
    ? 3
    : utilisation(p) >= NEAR_LIMIT_THRESHOLD
      ? 2
      : p.has_limit
        ? 1
        : 0;
}

/** The orders a narrow screen offers in place of sortable column headers. */
const NARROW_SORTS = {
  utilisation: {
    label: 'Utilisation',
    compare: (a: BudgetPrincipalRow, b: BudgetPrincipalRow) => utilisation(b) - utilisation(a),
  },
  spend: {
    label: 'Spend (MTD)',
    compare: (a: BudgetPrincipalRow, b: BudgetPrincipalRow) =>
      b.current_spend_usd - a.current_spend_usd,
  },
  status: {
    label: 'Status',
    compare: (a: BudgetPrincipalRow, b: BudgetPrincipalRow) => statusRank(b) - statusRank(a),
  },
  lastActive: {
    label: 'Last active',
    compare: (a: BudgetPrincipalRow, b: BudgetPrincipalRow) =>
      (b.last_active_at ?? '').localeCompare(a.last_active_at ?? ''),
  },
} as const;
type NarrowSort = keyof typeof NARROW_SORTS;

/**
 * The period's spend as a headline figure. A stat card is two across on a phone, so the cents go
 * from ten thousand dollars up and the figure is abbreviated from a million, to keep it on the card.
 */
function fmtSpendFigure(usd: number): string {
  if (usd >= 1_000_000) return `$${(usd / 1_000_000).toFixed(1)}M`;
  if (usd >= 10_000) return `$${Math.round(usd).toLocaleString('en-US')}`;
  return fmtUsd(usd);
}

function matchesQuery(p: BudgetPrincipalRow, q: string): boolean {
  const query = q.toLowerCase();
  return (
    p.principal_id.toLowerCase().includes(query) ||
    (p.display_name?.toLowerCase().includes(query) ?? false) ||
    (p.email?.toLowerCase().includes(query) ?? false) ||
    p.categories.some((c) => c.id.toLowerCase().includes(query))
  );
}

function SourceChip({ cat }: { cat: BudgetCategoryStatus }) {
  const status = chipStatus(cat);
  return (
    <Badge variant="elevated" size="sm" title={chipTitle(cat)}>
      {status && <StatusDot status={status} size="sm" aria-hidden />}
      {chipLabel(cat)}
    </Badge>
  );
}

/** One principal on a narrow screen: the figure that matters (spend against limit), then detail on tap. */
function PrincipalCard({ p, onOpen }: { p: BudgetPrincipalRow; onOpen: () => void }) {
  const display = principalDisplay(p.principal_id, p.principal_type, p);
  const status = principalStatus(p);
  return (
    <RecordCard
      title={display.primary}
      subtitle={display.secondary ?? undefined}
      trailing={<StatusLabel status={status.variant}>{status.label}</StatusLabel>}
      fields={[
        { label: 'Spend (MTD)', value: fmtUsd(p.current_spend_usd) },
        {
          label: 'Limit',
          value: p.has_limit
            ? `${fmtUsd(p.effective_limit_usd)}${fmtWindowSuffix(p.effective_reset_cadence ?? 'monthly')}`
            : 'No budget',
        },
        {
          label: 'Last active',
          value: p.last_active_at ? (
            <Text as="span" size="caption" truncate>
              <LocalTime at={p.last_active_at} />
            </Text>
          ) : (
            '—'
          ),
        },
      ]}
      footer={
        p.has_limit ? (
          <Progress
            value={p.effective_spend_usd}
            max={p.effective_limit_usd}
            label={`Budget utilisation for ${p.principal_id}`}
            showValue
          />
        ) : undefined
      }
      onClick={onOpen}
      label={`View details for ${display.primary}`}
    />
  );
}

interface BudgetPrincipalsTabProps {
  principals: BudgetPrincipalsView | null;
  /** The tenant budget is declared on the tenant's resource. */
  capDeclared?: boolean;
}

export function BudgetPrincipalsTab({ principals, capDeclared = false }: BudgetPrincipalsTabProps) {
  const isDesktop = useIsDesktop();
  const rows = useMemo(() => principals?.data ?? [], [principals]);
  const [selectedPrincipal, setSelectedPrincipal] = useState<BudgetPrincipalRow | null>(null);
  const [narrowSort, setNarrowSort] = useState<NarrowSort>('utilisation');

  const kpis = useMemo(() => {
    const budgeted = rows.filter((p) => p.has_limit);
    return {
      periodSpend: rows.reduce((sum, p) => sum + p.current_spend_usd, 0),
      budgeted: budgeted.length,
      nearLimit: budgeted.filter(
        (p) => !p.spend_limit_reached && utilisation(p) >= NEAR_LIMIT_THRESHOLD,
      ).length,
      blocked: budgeted.filter((p) => p.spend_limit_reached).length,
    };
  }, [rows]);

  const sortedRows = useMemo(
    () => [...rows].sort(NARROW_SORTS[narrowSort].compare),
    [rows, narrowSort],
  );

  const columns = useMemo<DataTableColumn<BudgetPrincipalRow>[]>(
    () => [
      {
        id: 'principal',
        header: 'Principal',
        gridWidth: 'minmax(0, 2fr)',
        minWidth: '10rem',
        locked: true,
        sortable: true,
        sortAccessor: (p) => principalDisplay(p.principal_id, p.principal_type, p).primary,
        cell: (p) => {
          const display = principalDisplay(p.principal_id, p.principal_type, p);
          return (
            <Stack gap="tight" minWidth="none">
              <Stack direction="horizontal" align="center" gap="tight">
                <Text size="caption" weight="emphasis" truncate title={display.primary}>
                  {display.primary}
                </Text>
                {p.principal_type && (
                  <Badge variant="secondary" size="sm">
                    {principalLabel(p.principal_type).toLowerCase()}
                  </Badge>
                )}
              </Stack>
              {display.secondary && (
                <Text size="caption" color="subtle" mono truncate title={display.secondary}>
                  {display.secondary}
                </Text>
              )}
            </Stack>
          );
        },
      },
      {
        id: 'sources',
        header: 'Budget Sources',
        gridWidth: 'minmax(0, 1.5fr)',
        minWidth: '8rem',
        wrap: true,
        filter: {
          mode: 'client',
          searchable: true,
          mono: true,
          options: [...new Set(rows.flatMap((p) => p.categories.map(sourceKey)))]
            .sort()
            .map((key) => ({ value: key, label: key })),
          filterFn: (p, selected) => p.categories.some((cat) => selected.has(sourceKey(cat))),
        },
        cell: (p) =>
          p.categories.length > 0 ? (
            <ClampedList
              items={p.categories}
              getKey={sourceKey}
              renderItem={(cat) => <SourceChip cat={cat} />}
              noun="budget sources"
              maxRows={2}
            />
          ) : (
            <Text size="caption" color="subtle">
              —
            </Text>
          ),
      },
      {
        id: 'limit',
        header: 'Effective Limit',
        gridWidth: '8rem',
        minWidth: '6rem',
        sortable: true,
        sortAccessor: (p) => p.effective_limit_usd,
        cell: (p) =>
          p.has_limit ? (
            <Text size="caption" mono>
              {fmtUsd(p.effective_limit_usd)}
              {fmtWindowSuffix(p.effective_reset_cadence ?? 'monthly')}
            </Text>
          ) : (
            <Text size="caption" color="subtle">
              No budget
            </Text>
          ),
      },
      {
        id: 'spend',
        header: 'Spend (MTD)',
        gridWidth: '8rem',
        minWidth: '8rem',
        headerTooltip: 'Month-to-date spend for the current period',
        sortable: true,
        sortAccessor: (p) => p.current_spend_usd,
        cell: (p) => (
          <Text size="caption" mono>
            {fmtUsd(p.current_spend_usd)}
          </Text>
        ),
      },
      {
        id: 'utilisation',
        header: 'Utilisation',
        gridWidth: '8rem',
        minWidth: '5.5rem',
        sortable: true,
        sortAccessor: utilisation,
        cell: (p) =>
          p.has_limit ? (
            <Progress
              value={p.effective_spend_usd}
              max={p.effective_limit_usd}
              label={`Budget utilisation for ${p.principal_id}`}
              showValue
            />
          ) : (
            <Text size="caption" color="subtle">
              —
            </Text>
          ),
      },
      {
        id: 'status',
        header: 'Status',
        gridWidth: '7rem',
        minWidth: '6rem',
        sortable: true,
        sortAccessor: statusRank,
        cell: (p) => {
          const status = principalStatus(p);
          return <StatusLabel status={status.variant}>{status.label}</StatusLabel>;
        },
      },
      {
        id: 'lastActive',
        header: 'Last Active',
        gridWidth: '8rem',
        minWidth: '6.5rem',
        sortable: true,
        sortAccessor: (p) => p.last_active_at ?? '',
        cell: (p) => (
          <Text size="caption" color="subtle">
            {p.last_active_at ? <LocalTime at={p.last_active_at} /> : '—'}
          </Text>
        ),
      },
    ],
    [rows],
  );

  return (
    <Stack gap="comfortable">
      <TabIntro
        title="Principals"
        description={`Spend against budget for the current period${principals ? ` (${principals.period})` : ''}.`}
      />

      <TenantCapCard cap={principals?.tenant_cap ?? null} declared={capDeclared} />

      <Grid cols={{ base: 2, lg: 4 }} gap="comfortable">
        <StatCard
          icon={<Icon name="dollar-sign" size="xs" />}
          label="Period spend"
          value={fmtSpendFigure(kpis.periodSpend)}
        />
        <StatCard
          icon={<Icon name="users" size="xs" />}
          label="Budgeted principals"
          value={kpis.budgeted}
        />
        <StatCard
          icon={<Icon name="triangle-alert" size="xs" />}
          label="Near limit"
          value={kpis.nearLimit}
        />
        <StatCard icon={<Icon name="circle-x" size="xs" />} label="Blocked" value={kpis.blocked} />
      </Grid>

      <StatusNotice tone="info">
        <Text size="supporting" color="muted">
          Role budgets are attributed from inference activity: a principal holding a budgeted role
          appears here after their first request of the period. The effective limit is the highest
          limit across all applicable role and grant budgets.
        </Text>
      </StatusNotice>

      {rows.length === 0 ? (
        <EmptyState
          icon="dollar-sign"
          title="No budget activity"
          description="No principals have budgets or spend this period. Assign budgets on the Role Budgets and Grant Budgets tabs."
        />
      ) : isDesktop ? (
        <DataTable
          data={rows}
          columns={columns}
          getRowKey={(p) => p.principal_id}
          noun="principals"
          searchPlaceholder="Search principals…"
          searchFn={(p, q) => matchesQuery(p, q)}
          defaultSortId="utilisation"
          defaultSortDir="desc"
          emptyMessage="No budget activity this period."
          filteredEmptyMessage="No principals match your search."
          onRowClick={setSelectedPrincipal}
          rowLabel={(p) =>
            `View details for ${principalDisplay(p.principal_id, p.principal_type, p).primary}`
          }
        />
      ) : (
        <RecordList
          data={sortedRows}
          getRowKey={(p) => p.principal_id}
          noun="principals"
          searchPlaceholder="Search principals…"
          searchFn={matchesQuery}
          emptyMessage="No budget activity this period."
          filteredEmptyMessage="No principals match your search."
          toolbar={
            <Stack direction="horizontal" align="center" gap="snug">
              <Text as="span" size="caption" color="subtle">
                Sort by
              </Text>
              <Stack grow minWidth="none">
                <NativeSelect
                  aria-label="Sort by"
                  value={narrowSort}
                  onChange={(e) => setNarrowSort(e.target.value as NarrowSort)}
                >
                  {Object.entries(NARROW_SORTS).map(([key, sort]) => (
                    <option key={key} value={key}>
                      {sort.label}
                    </option>
                  ))}
                </NativeSelect>
              </Stack>
            </Stack>
          }
          renderItem={(p) => <PrincipalCard p={p} onOpen={() => setSelectedPrincipal(p)} />}
        />
      )}

      <BudgetPrincipalDetailModal
        principal={selectedPrincipal}
        onClose={() => setSelectedPrincipal(null)}
      />
    </Stack>
  );
}
