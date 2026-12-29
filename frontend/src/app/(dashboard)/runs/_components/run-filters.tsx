'use client';

/**
 * @tier 3 — runs-scoped. The filters of the Runs page, in one toolbar above the timeline: the search,
 * whose runs, the agent, the source and the states with their counts.
 */

import type { ReactNode } from 'react';
import { Button, Icon, Input, NativeSelect, SegmentedControl, Stack, Text } from '@keelgate/hades';
import { ScrollRow, useIsWide, useTimeZone } from '@keelgate/components';
import { runErrorWords } from '@keelgate/lib/run-errors';
import type { AgentTypeRow } from '../../agents/_types';
import type { RunCounts } from '../_hooks/use-run-counts';
import {
  OUTCOMES,
  RUN_SOURCES,
  STATE_FILTERS,
  runCount,
  type QuickFilter,
  type RunFilters as Filters,
  type RunSourceFilter,
} from '../_types';

type Change = (change: Partial<Filters>) => void;

export function StateFilter({
  counts,
  value,
  onChange,
}: {
  counts: RunCounts;
  value: QuickFilter;
  onChange: Change;
}) {
  return (
    <ScrollRow>
      <SegmentedControl
        aria-label="Runs by state"
        value={value}
        onChange={(quick) => onChange({ quick: quick as QuickFilter, outcome: null })}
        options={STATE_FILTERS.map(({ value: quick, label }) => ({
          value: quick,
          label,
          count: counts.stats ? runCount(counts.stats, quick).toLocaleString('en-US') : '–',
        }))}
      />
    </ScrollRow>
  );
}

export function RunSearch({ value, onChange }: { value: string; onChange: (q: string) => void }) {
  return (
    <Input
      type="search"
      value={value}
      onChange={(e) => onChange(e.target.value)}
      placeholder="Search runs…"
      aria-label="Search runs"
    />
  );
}

/** "since Dec 20, 09:00", "Dec 20, 09:00 to 12:00", "Dec 20, 00:00 to Dec 21, 00:00" */
export function endedWords(after: string | null, before: string | null, timeZone: string): string {
  const at = (iso: string, options: Intl.DateTimeFormatOptions) =>
    new Date(iso).toLocaleString('en-US', { ...options, timeZone });
  const day = (iso: string) => at(iso, { month: 'short', day: 'numeric' });
  const time = (iso: string) => at(iso, { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });
  const full = (iso: string) => `${day(iso)}, ${time(iso)}`;
  if (after === null) return before === null ? '' : `before ${full(before)}`;
  if (before === null) return `since ${full(after)}`;
  return `${full(after)} to ${day(after) === day(before) ? time(before) : full(before)}`;
}

/** The filters a link to the page set, each with the button that takes it away. */
export function PastOnly({ filters, onChange }: { filters: Filters; onChange: Change }) {
  const timeZone = useTimeZone();
  const { endedAfter, endedBefore, error, outcome } = filters;
  const set = [
    ...(outcome !== null
      ? [{ key: 'outcome', words: OUTCOMES[outcome].label, clear: { outcome: null } }]
      : []),
    ...(error !== null
      ? [{ key: 'error', words: runErrorWords(error), clear: { error: null } }]
      : []),
    ...(endedAfter !== null || endedBefore !== null
      ? [
          {
            key: 'ended',
            words: `Ended ${endedWords(endedAfter, endedBefore, timeZone)}`,
            clear: { endedAfter: null, endedBefore: null },
          },
        ]
      : []),
  ];
  return (
    <Stack direction="horizontal" align="center" gap="snug" wrap role="group" aria-label="Only">
      {set.map(({ key, words, clear }) => (
        <Button
          key={key}
          size="xs"
          variant="outline"
          shape="pill"
          aria-label={`Remove the filter: ${words}`}
          onClick={() => onChange(clear)}
        >
          {words}
          <Icon name="close" size="2xs" />
        </Button>
      ))}
    </Stack>
  );
}

function Whose({ mine, onChange }: { mine: boolean; onChange: Change }) {
  return (
    <SegmentedControl
      aria-label="Whose runs"
      value={mine ? 'mine' : 'everyone'}
      onChange={(whose) => onChange({ mine: whose === 'mine' })}
      options={[
        { value: 'everyone', label: 'Everyone' },
        { value: 'mine', label: 'Mine' },
      ]}
    />
  );
}

export interface ScopeFiltersProps {
  filters: Filters;
  onChange: Change;
  agents: AgentTypeRow[];
  agentsError: boolean;
}

function AgentsError() {
  // The selects beside it ask for the row's full width, which would wrap this word by word.
  return (
    <Stack shrink>
      <Text size="caption" color="muted">
        Could not load agents.
      </Text>
    </Stack>
  );
}

/** Whose runs, the agent and the source: one row that scrolls inside itself. */
export function ScopeSelects({ filters, onChange, agents, agentsError }: ScopeFiltersProps) {
  return (
    <ScrollRow>
      <Stack direction="horizontal" align="center" gap="snug" style={{ width: 'max-content' }}>
        <Whose mine={filters.mine} onChange={onChange} />
        {agentsError ? (
          <AgentsError />
        ) : (
          <NativeSelect
            value={filters.agentTypeId ?? ''}
            onChange={(e) => onChange({ agentTypeId: e.target.value || null })}
            aria-label="Filter by agent"
          >
            <option value="">All agents</option>
            {agents.map((a) => (
              <option key={a.id} value={a.id}>
                {a.name}
              </option>
            ))}
          </NativeSelect>
        )}
        <NativeSelect
          value={filters.source ?? ''}
          onChange={(e) => onChange({ source: (e.target.value || null) as RunSourceFilter | null })}
          aria-label="Filter by source"
        >
          <option value="">All sources</option>
          {RUN_SOURCES.map((s) => (
            <option key={s.value} value={s.value}>
              {s.label}
            </option>
          ))}
        </NativeSelect>
      </Stack>
    </ScrollRow>
  );
}

/** The search and the filters, then the states at the far end. Each goes to a new line when it does not fit. */
export function Toolbar({
  search,
  filters,
  states,
}: {
  search: ReactNode;
  filters: ReactNode;
  states: ReactNode;
}) {
  const wide = useIsWide();
  return (
    <Stack
      direction={wide ? 'horizontal' : 'vertical'}
      align={wide ? 'center' : 'stretch'}
      justify="between"
      gap="snug"
      wrap={wide}
      minWidth="none"
    >
      <Stack
        direction={wide ? 'horizontal' : 'vertical'}
        align={wide ? 'center' : 'stretch'}
        gap="snug"
        wrap={wide}
        minWidth="none"
      >
        <Stack minWidth="none" {...(wide && { style: { width: '16rem' } })}>
          {search}
        </Stack>
        {filters}
      </Stack>
      {states}
    </Stack>
  );
}
