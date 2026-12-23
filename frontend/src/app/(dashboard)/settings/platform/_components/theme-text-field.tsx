'use client';

/**
 * @tier 3 — settings-scoped. The document of a theme as text, with the numbers of its lines and each
 * fault beside the line it is on.
 */

import { useId, useState } from 'react';
import { Show, Stack, Text, Textarea } from '@keelgate/hades';
import type { ThemeFault } from '../_types';
import { lineOf } from './theme-document';

/** What the bare Textarea draws with: its line height, and its padding above and below. */
const LINE = 21;
const ABOVE = 12;
const BELOW = 20;

export interface ThemeTextFieldProps {
  value: string;
  faults: readonly ThemeFault[];
  readOnly: boolean;
  placeholder: string;
  onChange: (text: string) => void;
}

export function ThemeTextField({
  value,
  faults,
  readOnly,
  placeholder,
  onChange,
}: ThemeTextFieldProps) {
  const listId = useId();
  const [focused, setFocused] = useState(false);
  const lines = Math.max(8, value.split('\n').length);
  const found = faults
    .map((fault) => ({ line: lineOf(value, fault.path), message: fault.message }))
    .sort((a, b) => a.line - b.line);
  const marked = new Set(found.map(({ line }) => line));
  const written = value.split('\n');
  /** On a long line the words would cover the text. The list below has them as well. */
  const hasRoom = (line: number) => (written[line - 1]?.length ?? 0) <= 24;

  return (
    <Stack gap="cozy" minWidth="none">
      <Stack
        direction="horizontal"
        gap="none"
        position="relative"
        overflow="auto"
        style={{
          maxHeight: 480,
          borderRadius: 'var(--radius-md)',
          background: 'var(--color-surface)',
          boxShadow: focused
            ? '0 0 0 2px var(--color-accent)'
            : 'inset 0 0 0 1px var(--color-border-subtle)',
        }}
      >
        <Stack
          aria-hidden
          gap="none"
          shrink
          textAlign="end"
          paddingInline="cozy"
          style={{ paddingTop: ABOVE, userSelect: 'none' }}
        >
          {Array.from({ length: lines }, (_, i) => (
            <Text
              key={i}
              as="span"
              size="caption"
              mono
              color={marked.has(i + 1) ? 'status-error' : 'subtle'}
              {...{ style: { lineHeight: `${LINE}px` } }}
            >
              {i + 1}
            </Text>
          ))}
        </Stack>
        <Stack grow minWidth="none" position="relative">
          <Textarea
            variant="bare"
            mono
            wrap="off"
            spellCheck={false}
            aria-label="Theme document"
            aria-describedby={found.length > 0 ? listId : undefined}
            aria-invalid={found.length > 0}
            readOnly={readOnly}
            placeholder={placeholder}
            value={value}
            onChange={(e) => onChange(e.target.value)}
            onFocus={() => setFocused(true)}
            onBlur={() => setFocused(false)}
            style={{
              height: lines * LINE + BELOW,
              paddingInlineStart: 0,
              overflowY: 'hidden',
              whiteSpace: 'pre',
            }}
          />
          {/* On a phone the text needs the whole line, and the list below says the same. */}
          <Show above="sm">
            {[...marked].filter(hasRoom).map((line) => (
              <Stack
                key={line}
                aria-hidden
                position="absolute"
                justify="center"
                paddingInline="snug"
                style={{
                  top: ABOVE + (line - 1) * LINE,
                  right: 8,
                  height: LINE,
                  maxWidth: '55%',
                  pointerEvents: 'none',
                  borderRadius: 'var(--radius-sm)',
                  background: 'var(--color-surface-overlay)',
                }}
              >
                <Text as="span" size="caption" color="status-error" truncate>
                  {found.find((fault) => fault.line === line)!.message}
                </Text>
              </Stack>
            ))}
          </Show>
        </Stack>
      </Stack>
      {found.length > 0 && (
        <Stack id={listId} gap="tight">
          {found.map(({ line, message }) => (
            <Text
              key={`${line}:${message}`}
              size="supporting"
              color="status-error"
              {...{ style: { overflowWrap: 'anywhere' } }}
            >
              {`Line ${line}: ${message}`}
            </Text>
          ))}
        </Stack>
      )}
    </Stack>
  );
}
