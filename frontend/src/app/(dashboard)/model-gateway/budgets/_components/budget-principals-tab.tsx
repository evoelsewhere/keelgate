/** @tier 3 — budgets-page-scoped. Who has spent what against which limit. */
'use client';

import { useMemo, useState } from 'react';
import { Button, EmptyState, Progress, SegmentedControl, Stack, Text } from '@keelgate/hades';
import {
  RecordCard,
  RecordList,
  ScrollRow,
  SmartTable,
  principalLabel,
  useFitsTable,
  useNow,
  useTimeZone,
} from '@keelgate/components';
import type { DataTableColumn } from '@keelgate/components';
import { fmtUsd } from '@keelgate/utils';
import type { BudgetPrincipalRow, BudgetPrincipalsView } from '../../_types';
import { lastUsedWords } from '../../keys/_components/key-words';
import { principalDisplay } from './principal-display';
import { BudgetPrincipalDetailModal } from './budget-principal-detail-modal';
import {
  budgetState,
  decidingSource,
  limitWords,
  sourceDetail,
  sourceName,
  usedRank,
  type BudgetState,
} from './budget-principal-format';
import { StateWords } from './state-words';

/** The states a figure above the list can narrow it to. */
export type StateFilter = Extract<BudgetState, 'blocked' | 'near'>;

const KINDS = [
  { value: 'HUMAN', label: 'People' },
  { value: 'AGENT', label: 'Agents' },
  { value: 'SERVICE', label: 'Triggers' },
  { value: 'PAT', label: 'Keys' },
];

const nameOf = (p: BudgetPrincipalRow) =>
  principalDisplay(p.principal_id, p.principal_type, p).primary;

function matchesQuery(p: BudgetPrincipalRow, q: string): boolean {
  return [p.principal_id, p.display_name, p.email, ...p.categories.map((c) => c.id)].some((v) =>
    v?.toLowerCase().includes(q),
  );
}

/** "$802.50 of $800 a month", or the month's spend where nothing limits it. */
const spendWords = (p: BudgetPrincipalRow) =>
  p.has_limit
    ? `${fmtUsd(p.effective_spend_usd)} of ${limitWords(p.effective_limit_usd, p.effective_reset_cadence)}`
    : `${fmtUsd(p.current_spend_usd)} this month`;

function SpendBar({ p }: { p: BudgetPrincipalRow }) {
  return (
    <Progress
      value={p.effective_spend_usd}
      max={p.effective_limit_usd}
      size="sm"
      showValue
      label={`Share of the limit used by ${nameOf(p)}`}
    />
  );
}

/** The deciding source, with a count of the others; all of them are in the tooltip. */
function ComesFrom({ p }: { p: BudgetPrincipalRow }) {
  const first = decidingSource(p);
  if (!first) {
    return (
      <Text as="span" size="supporting" color="subtle">
        None
      </Text>
    );
  }
  const name = nameOf(p);
  const more = p.categories.length - 1;
  return (
    <Text
      size="supporting"
      color="muted"
      truncate
      title={p.categories
        .map((c) => [sourceName(c, name), sourceDetail(c)].filter(Boolean).join(': '))
        .join('\n')}
    >
      {more > 0 ? `${sourceName(first, name)} +${more}` : sourceName(first, name)}
    </Text>
  );
}

interface BudgetPrincipalsTabProps {
  principals: BudgetPrincipalsView | null;
  /** Why the list did not load. */
  error?: string | null;
  onRetry?: () => void;
  /** The figure chosen above the list. */
  filter?: StateFilter | null;
  onClearFilter?: () => void;
}

export function BudgetPrincipalsTab({
  principals,
  error = null,
  onRetry,
  filter = null,
  onClearFilter,
}: BudgetPrincipalsTabProps) {
  const fitsTable = useFitsTable();
  const now = useNow();
  const timeZone = useTimeZone();
  const [kind, setKind] = useState('all');
  const [selected, setSelected] = useState<BudgetPrincipalRow | null>(null);

  const all = useMemo(
    () => [...(principals?.data ?? [])].sort((a, b) => usedRank(b) - usedRank(a)),
    [principals],
  );
  const inState = filter ? all.filter((p) => budgetState(p) === filter) : all;
  const kinds = KINDS.map((k) => ({
    ...k,
    count: inState.filter((p) => p.principal_type === k.value).length,
  })).filter((k) => all.some((p) => p.principal_type === k.value));
  const shown = kind === 'all' ? inState : inState.filter((p) => p.principal_type === kind);

  const lastActive = (p: BudgetPrincipalRow) =>
    lastUsedWords(p.last_active_at ?? undefined, now, timeZone);

  const columns: DataTableColumn<BudgetPrincipalRow>[] = [
    {
      id: 'caller',
      header: 'Caller',
      gridWidth: 'minmax(0, 1.5fr)',
      minWidth: '12rem',
      locked: true,
      sortable: true,
      sortAccessor: nameOf,
      cell: (p) => (
        <Stack gap="none" minWidth="none">
          <Text size="supporting" weight="emphasis" truncate title={p.principal_id}>
            {nameOf(p)}
          </Text>
          {p.principal_type && (
            <Text size="caption" color="subtle">
              {principalLabel(p.principal_type)}
            </Text>
          )}
        </Stack>
      ),
    },
    {
      id: 'spend',
      header: 'Spend and limit',
      gridWidth: '15rem',
      minWidth: '15rem',
      sortable: true,
      sortAccessor: usedRank,
      cell: (p) => (
        <Stack gap="tight" minWidth="none">
          <Text size="supporting" tabular truncate title={spendWords(p)}>
            {spendWords(p)}
          </Text>
          {p.has_limit && <SpendBar p={p} />}
        </Stack>
      ),
    },
    {
      id: 'from',
      header: 'Comes from',
      gridWidth: 'minmax(0, 1.5fr)',
      minWidth: '10rem',
      cell: (p) => <ComesFrom p={p} />,
    },
    {
      id: 'status',
      header: 'Status',
      gridWidth: '8rem',
      minWidth: '8rem',
      cell: (p) => <StateWords state={budgetState(p)} />,
    },
    {
      id: 'lastActive',
      header: 'Last active',
      gridWidth: '7.5rem',
      minWidth: '7rem',
      sortable: true,
      sortAccessor: (p) => p.last_active_at ?? '',
      cell: (p) => (
        <Text size="supporting" color="muted">
          {lastActive(p)}
        </Text>
      ),
    },
  ];

  const kindFilter =
    kinds.length > 1 ? (
      <SegmentedControl
        aria-label="Filter callers by kind"
        value={kind}
        onChange={setKind}
        options={[{ value: 'all', label: 'All', count: inState.length }, ...kinds]}
      />
    ) : undefined;

  const nothing = error ? (
    <Stack role="alert">
      <EmptyState
        bare
        icon="triangle-alert"
        title="Budgets did not load"
        description={error}
        action={
          onRetry && (
            <Button variant="outline" onClick={onRetry}>
              Try again
            </Button>
          )
        }
      />
    </Stack>
  ) : all.length === 0 ? (
    <EmptyState
      bare
      icon="dollar-sign"
      title="No spend this month"
      description="Callers appear here after their first request."
    />
  ) : undefined;

  const shared = {
    noun: 'callers',
    searchPlaceholder: 'Search callers…',
    searchFn: matchesQuery,
    filtered: filter !== null || kind !== 'all',
    onClearFilters: () => {
      setKind('all');
      onClearFilter?.();
    },
    emptyMessage: 'No spend this month',
    filteredEmptyMessage: 'No callers match',
    bodyState: nothing,
  };

  return (
    <>
      {fitsTable ? (
        <SmartTable
          {...shared}
          tableId="budgetCallers"
          data={shown}
          columns={columns}
          getRowKey={(p) => p.principal_id}
          defaultSortId="spend"
          defaultSortDir="desc"
          onRowClick={setSelected}
          rowLabel={(p) => `View ${nameOf(p)}`}
          quickFilters={kindFilter}
        />
      ) : (
        <RecordList
          {...shared}
          data={shown}
          getRowKey={(p) => p.principal_id}
          toolbar={kindFilter && <ScrollRow>{kindFilter}</ScrollRow>}
          renderItem={(p) => (
            <RecordCard
              title={nameOf(p)}
              subtitle={spendWords(p)}
              trailing={<StateWords state={budgetState(p)} />}
              footer={p.has_limit ? <SpendBar p={p} /> : undefined}
              label={`View ${nameOf(p)}`}
              onClick={() => setSelected(p)}
            />
          )}
        />
      )}
      <BudgetPrincipalDetailModal principal={selected} onClose={() => setSelected(null)} />
    </>
  );
}
