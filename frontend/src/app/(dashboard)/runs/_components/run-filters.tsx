'use client';

/**
 * @tier 3 — runs-scoped. The filters of the Runs page. The states with their counts and the search
 * stand above the timeline. Whose runs, the agent and the source stand beside it as lists on a wide
 * screen, and under the search as selects on a narrow one.
 */

import { useState, type ReactNode } from 'react';
import {
  Button,
  Heading,
  Icon,
  Input,
  NativeSelect,
  SegmentedControl,
  Stack,
  Text,
} from '@keelgate/hades';
import { AgentAvatar, ScrollRow, useIsWide, useTimeZone } from '@keelgate/components';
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
  return (
    <Text size="caption" color="muted">
      Could not load agents.
    </Text>
  );
}

/** Below the width of the list beside the timeline: one row that scrolls inside itself. */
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

function Choice({
  selected,
  onSelect,
  icon,
  children,
}: {
  selected: boolean;
  onSelect: () => void;
  icon?: ReactNode;
  children: string;
}) {
  return (
    <Button
      variant={selected ? 'outline' : 'ghost'}
      size="sm"
      aria-pressed={selected}
      onClick={onSelect}
      title={children}
      style={{
        width: '100%',
        justifyContent: 'flex-start',
        // Without a border the unselected ones would shift by its width.
        ...(!selected && { border: '1px solid transparent' }),
      }}
    >
      {icon}
      <Text as="span" size="caption" color={selected ? 'foreground' : 'muted'} truncate>
        {children}
      </Text>
    </Button>
  );
}

function Group({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Stack gap="tight" role="group" aria-label={`Filter by ${title.toLowerCase()}`} align="stretch">
      <Stack paddingInline="cozy" paddingBottom="tight">
        <Heading variant="label">{title}</Heading>
      </Stack>
      {children}
    </Stack>
  );
}

const SOURCE_ICON = {
  none: 'user',
  webhook: 'zap',
  scheduled: 'clock',
  event: 'activity',
} as const;

/** Agents beyond this many wait behind a button. */
const AGENTS_SHOWN = 8;

/** The lists beside the timeline. */
export function ScopeLists({ filters, onChange, agents, agentsError }: ScopeFiltersProps) {
  const [all, setAll] = useState(false);
  // The picked agent stays in view.
  const shown = agents.filter((a, i) => all || i < AGENTS_SHOWN || a.id === filters.agentTypeId);
  return (
    <Stack gap="relaxed" align="stretch" style={{ width: '13rem' }} shrink>
      <Whose mine={filters.mine} onChange={onChange} />
      <Group title="Agent">
        {agentsError ? (
          <Stack paddingInline="cozy">
            <AgentsError />
          </Stack>
        ) : (
          <>
            <Choice
              selected={filters.agentTypeId === null}
              onSelect={() => onChange({ agentTypeId: null })}
            >
              All agents
            </Choice>
            {shown.map((a) => (
              <Choice
                key={a.id}
                selected={filters.agentTypeId === a.id}
                onSelect={() => onChange({ agentTypeId: a.id })}
                icon={<AgentAvatar slug={a.slug} size={20} />}
              >
                {a.name}
              </Choice>
            ))}
            {shown.length < agents.length && (
              <Button size="sm" variant="muted" onClick={() => setAll(true)}>
                {`Show ${agents.length - shown.length} more`}
              </Button>
            )}
          </>
        )}
      </Group>
      <Group title="Source">
        <Choice selected={filters.source === null} onSelect={() => onChange({ source: null })}>
          All sources
        </Choice>
        {RUN_SOURCES.map((s) => (
          <Choice
            key={s.value}
            selected={filters.source === s.value}
            onSelect={() => onChange({ source: s.value })}
            icon={<Icon name={SOURCE_ICON[s.value]} size="xs" color="muted" />}
          >
            {s.label}
          </Choice>
        ))}
      </Group>
    </Stack>
  );
}

/** The search and the states: one row, or two on a phone. */
export function Toolbar({ search, states }: { search: ReactNode; states: ReactNode }) {
  const wide = useIsWide();
  return (
    <Stack
      direction={wide ? 'horizontal' : 'vertical'}
      align={wide ? 'center' : 'stretch'}
      justify="between"
      gap="snug"
      minWidth="none"
    >
      <Stack minWidth="none" {...(wide && { style: { width: '20rem' } })}>
        {search}
      </Stack>
      {states}
    </Stack>
  );
}
