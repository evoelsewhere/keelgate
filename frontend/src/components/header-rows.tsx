'use client';

/** @tier 2 — keelgate-domain-aware: the headers that carry a credential to an upstream. Used by: connections, mcp-gateway. */

import { useRef } from 'react';
import { Button, Grid, Icon, Input, Stack, Text } from '@keelgate/hades';

/** One header as it is typed. `key` only keeps the row's inputs apart. */
export interface HeaderRow {
  key: number;
  name: string;
  prefix: string;
  value: string;
}

let nextKey = 0;

export const headerRow = (name = '', prefix = '', value = ''): HeaderRow => ({
  key: ++nextKey,
  name,
  prefix,
  value,
});

/** The most headers of one kind the platform accepts. */
const MAX_HEADERS = 8;

export interface HeaderRowsProps {
  /** Names the group and each of its inputs, such as "Credential header". */
  label: string;
  hint?: string;
  rows: HeaderRow[];
  onChange: (rows: HeaderRow[]) => void;
  /** Asks for the text before the credential, such as "Bearer ". */
  withPrefix?: boolean;
  /** Asks for a value: write only when `secretValue`. */
  withValue?: boolean;
  secretValue?: boolean;
  /** Shown in an empty value input, for a stored value that stays. */
  valuePlaceholder?: (row: HeaderRow) => string | undefined;
  /** What a row's value is, when it has a name of its own, such as a plugin option's title. */
  valueLabel?: (row: HeaderRow) => string | undefined;
}

export function HeaderRows({
  label,
  hint,
  rows,
  onChange,
  withPrefix = false,
  withValue = false,
  secretValue = false,
  valuePlaceholder,
  valueLabel,
}: HeaderRowsProps) {
  const addRef = useRef<HTMLButtonElement>(null);
  const set = (key: number, patch: Partial<HeaderRow>) =>
    onChange(rows.map((row) => (row.key === key ? { ...row, ...patch } : row)));

  return (
    <Stack gap="snug" role="group" aria-label={label} minWidth="none">
      <Stack gap="none">
        <Text size="supporting" weight="emphasis">
          {label}s
        </Text>
        {hint && (
          <Text size="caption" color="muted">
            {hint}
          </Text>
        )}
      </Stack>
      {rows.map((row, index) => {
        const nth = `${label} ${index + 1}`;
        return (
          <Stack key={row.key} direction="horizontal" align="start" gap="tight" minWidth="none">
            {/* One column on a phone, one row from a tablet width. */}
            <Stack grow minWidth="none">
              <Grid cols={{ base: 1, sm: withPrefix && withValue ? 3 : 2 }} gap="tight">
                <Input
                  mono
                  aria-label={`${nth} name`}
                  placeholder="Header name"
                  value={row.name}
                  onChange={(e) => set(row.key, { name: e.target.value })}
                />
                {withPrefix && (
                  <Input
                    mono
                    aria-label={`${nth} prefix`}
                    placeholder="Prefix"
                    value={row.prefix}
                    onChange={(e) => set(row.key, { prefix: e.target.value })}
                  />
                )}
                {withValue && (
                  <Input
                    mono
                    type={secretValue ? 'password' : 'text'}
                    autoComplete="off"
                    spellCheck={false}
                    aria-label={valueLabel?.(row) ?? `${nth} value`}
                    placeholder={valuePlaceholder?.(row) ?? valueLabel?.(row) ?? 'Value'}
                    value={row.value}
                    onChange={(e) => set(row.key, { value: e.target.value })}
                  />
                )}
              </Grid>
            </Stack>
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              aria-label={`Remove ${nth.toLowerCase()}`}
              onClick={() => {
                onChange(rows.filter((r) => r.key !== row.key));
                addRef.current?.focus();
              }}
            >
              <Icon name="close" size="2xs" color="subtle" />
            </Button>
          </Stack>
        );
      })}
      <Stack direction="horizontal">
        <Button
          ref={addRef}
          type="button"
          variant="ghost"
          size="sm"
          disabled={rows.length >= MAX_HEADERS}
          onClick={() => onChange([...rows, headerRow()])}
        >
          <Icon name="plus" size="2xs" />
          Add {label.toLowerCase()}
        </Button>
      </Stack>
    </Stack>
  );
}
