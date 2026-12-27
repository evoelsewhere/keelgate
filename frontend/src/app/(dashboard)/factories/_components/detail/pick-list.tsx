'use client';

/** @tier 3: factories-scoped. Some of a list, or all of it: a switch, and under it a search and a checkbox for each entry. */

import { useState } from 'react';
import { Checkbox, Icon, Input, Stack, Text, ToggleRow } from '@keelgate/hades';

export interface PickOption {
  value: string;
  label: string;
  detail?: string;
}

/** With more than this the list gets a search box. */
const SEARCH_FROM = 8;

export interface PickListProps {
  /** Names the entries: "connections". */
  noun: string;
  label: string;
  description: string;
  options: PickOption[];
  /** Why the options could not be read. What is chosen stays. */
  error?: string | undefined;
  /** Null allows everything. */
  value: string[] | null;
  onChange: (next: string[] | null) => void;
  disabled: boolean;
}

export function PickList({
  noun,
  label,
  description,
  options,
  error,
  value,
  onChange,
  disabled,
}: PickListProps) {
  const [search, setSearch] = useState('');
  // What was chosen and is no longer offered can still be taken away.
  const gone = (value ?? []).filter((v) => !options.some((o) => o.value === v));
  const all = [
    ...options,
    ...gone.map((v) => ({ value: v, label: v, detail: 'Not among those offered' })),
  ];
  const query = search.trim().toLowerCase();
  const shown = all.filter((o) => `${o.label} ${o.value}`.toLowerCase().includes(query));
  return (
    <Stack gap="snug">
      <ToggleRow
        label={label}
        description={description}
        checked={value !== null}
        disabled={disabled}
        onChange={(on) => onChange(on ? [] : null)}
      />
      {value !== null && (
        <Stack gap="snug" role="group" aria-label={`Allowed ${noun}`}>
          {error && (
            <Text size="caption" color="status-error" role="alert">
              The {noun} did not load. {error}
            </Text>
          )}
          {all.length >= SEARCH_FROM && (
            <Input
              type="search"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder={`Search ${noun}…`}
              aria-label={`Search ${noun}`}
              startAdornment={<Icon name="search" size="2xs" label="" />}
            />
          )}
          <Stack gap="snug" maxHeight="scroll-sm" overflowY="auto" paddingBlock="tight">
            {shown.map((o) => (
              <Checkbox
                key={o.value}
                checked={value.includes(o.value)}
                disabled={disabled}
                onChange={(on) =>
                  onChange(on ? [...value, o.value] : value.filter((v) => v !== o.value))
                }
              >
                <Stack gap="none" minWidth="none">
                  <Text as="span" size="supporting" style={{ overflowWrap: 'anywhere' }}>
                    {o.label}
                  </Text>
                  {o.detail && (
                    <Text
                      as="span"
                      size="caption"
                      color="muted"
                      style={{ overflowWrap: 'anywhere' }}
                    >
                      {o.detail}
                    </Text>
                  )}
                </Stack>
              </Checkbox>
            ))}
            {shown.length === 0 && !error && (
              <Text size="caption" color="subtle">
                {query ? `No ${noun} match.` : `There are no ${noun} yet.`}
              </Text>
            )}
          </Stack>
          {value.length === 0 && (
            <Text size="caption" color="muted">
              Nothing is chosen, so its agents may use none.
            </Text>
          )}
        </Stack>
      )}
    </Stack>
  );
}
