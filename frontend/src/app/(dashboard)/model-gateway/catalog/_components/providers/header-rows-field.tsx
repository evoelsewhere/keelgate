'use client';

/** @tier 3 — model-gateway-scoped. Promote to src/components/ if a second feature needs this. */
import { useId } from 'react';
import { Button, Icon, Input, Stack, Text } from '@keelgate/hades';
import type { ProviderHeader } from '../../../_services/catalog-server';
import { headerProblems, MAX_HEADERS } from '../../_utils/cloud-providers';

interface HeaderRowsFieldProps {
  value: ProviderHeader[];
  onChange: (next: ProviderHeader[]) => void;
  /** The person has tried to save, so a missing name is said too. */
  submitted: boolean;
}

/** Extra request headers as rows of name and value. */
export function HeaderRowsField({ value, onChange, submitted }: HeaderRowsFieldProps) {
  const id = useId();
  const problems = headerProblems(value);
  const set = (index: number, next: Partial<ProviderHeader>) =>
    onChange(value.map((row, i) => (i === index ? { ...row, ...next } : row)));

  return (
    <Stack gap="snug" role="group" aria-label="Extra headers">
      <Text size="caption" weight="emphasis" color="muted">
        Extra headers
      </Text>
      <Text size="caption" color="muted">
        Sent with every request to this provider. Everyone who can read the catalog sees them, so
        they are not for secrets.
      </Text>
      {value.map((row, i) => {
        // A name that is still to be typed is no mistake until the person saves.
        const error = submitted || row.name.trim() ? problems[i] : undefined;
        const errorId = `${id}-${i}-error`;
        return (
          <Stack key={i} gap="tight">
            <Stack direction="horizontal" align="center" gap="snug">
              {/* On a phone the value goes under the name, so both can be read. */}
              <Stack direction="horizontal" wrap gap="snug" grow minWidth="none">
                <Stack style={{ flex: '2 1 12rem', minWidth: 0 }}>
                  <Input
                    mono
                    aria-label={`Header ${i + 1} name`}
                    placeholder="anthropic-beta"
                    autoComplete="off"
                    spellCheck={false}
                    value={row.name}
                    onChange={(e) => set(i, { name: e.target.value })}
                    hasError={error !== undefined}
                    {...(error && { 'aria-describedby': errorId, 'aria-invalid': true })}
                  />
                </Stack>
                <Stack style={{ flex: '3 1 12rem', minWidth: 0 }}>
                  <Input
                    mono
                    aria-label={`Header ${i + 1} value`}
                    placeholder="value"
                    autoComplete="off"
                    spellCheck={false}
                    value={row.value}
                    onChange={(e) => set(i, { value: e.target.value })}
                  />
                </Stack>
              </Stack>
              <Button
                type="button"
                variant="ghost"
                size="icon-sm"
                aria-label={`Remove header ${row.name || i + 1}`}
                onClick={() => onChange(value.filter((_, n) => n !== i))}
              >
                <Icon name="close" size="2xs" />
              </Button>
            </Stack>
            {error && (
              <Text size="caption" color="status-error" id={errorId} role="alert">
                {error}
              </Text>
            )}
          </Stack>
        );
      })}
      <Stack direction="horizontal">
        <Button
          type="button"
          variant="ghost"
          size="sm"
          disabled={value.length >= MAX_HEADERS}
          onClick={() => onChange([...value, { name: '', value: '' }])}
        >
          <Icon name="plus" size="xs" />
          Add header
        </Button>
      </Stack>
    </Stack>
  );
}
