'use client';

/**
 * @tier 3 — environments-scoped. What recent runs used of a size: one line, a bar against the
 * limit, the services that ran out of memory and the size the figures suggest.
 */

import { Button, Progress, Stack, StatusDot, Text } from '@keelgate/hades';
import type { EnvironmentUsage, SizeSuggestion, SoftwareCatalog } from '@keelgate/shared/api';
import { entryOf } from '../_lib/software-rules';
import { formatBytes } from './environment-size';

const LABELS = { small: 'Small', medium: 'Medium', large: 'Large', 'x-large': 'X-Large' };

const runsWord = (n: number) => (n === 1 ? '1 run' : `${n} runs`);

export interface SizeUsageNoteProps {
  usage: EnvironmentUsage | undefined;
  /** The memory of the sandbox the figures are compared with, in bytes. */
  limitBytes: number;
  catalog: SoftwareCatalog | null | undefined;
  /** Sets the suggested size. Left out where the size cannot be changed, or is already chosen. */
  onApply?: ((suggestion: SizeSuggestion) => void) | undefined;
}

function Warning({ children }: { children: React.ReactNode }) {
  return (
    <Stack direction="horizontal" align="baseline" gap="tight">
      <StatusDot status="degraded" size="sm" />
      <Text as="span" size="caption" color="muted">
        {children}
      </Text>
    </Stack>
  );
}

export function SizeUsageNote({ usage, limitBytes, catalog, onApply }: SizeUsageNoteProps) {
  if (!usage) return null;
  const { suggestion } = usage;
  const share = limitBytes > 0 ? (usage.peak_memory_bytes / limitBytes) * 100 : 0;
  return (
    <Stack gap="snug" role="group" aria-label="What runs used">
      <Text size="caption" color="muted">
        {`${runsWord(usage.runs)} of the last ${usage.days} days used at most ${formatBytes(usage.peak_memory_bytes)}`}
        {limitBytes > 0 && ` of ${formatBytes(limitBytes)}`} of memory.
      </Text>
      {limitBytes > 0 && (
        <Progress
          size="sm"
          label="Highest memory use against the size"
          value={Math.min(share, 100)}
          variant={share >= 90 || usage.out_of_memory_runs > 0 ? 'degraded' : 'default'}
        />
      )}
      {suggestion && (
        <Stack direction="horizontal" align="center" gap="snug" wrap>
          <Text as="span" size="caption">
            {/* Without such a run the reason repeats the line above, so a short one stands. */}
            {usage.out_of_memory_runs > 0
              ? suggestion.reason
              : `${LABELS[suggestion.size]} is enough for that.`}
          </Text>
          {onApply && (
            <Button variant="outline" size="xs" onClick={() => onApply(suggestion)}>
              Apply {LABELS[suggestion.size]}
            </Button>
          )}
        </Stack>
      )}
      {/* A suggestion for runs out of memory says this itself. */}
      {usage.out_of_memory_runs > 0 && !suggestion && (
        <Warning>{runsWord(usage.out_of_memory_runs)} ran out of memory in the sandbox.</Warning>
      )}
      {usage.services
        .filter((s) => s.out_of_memory_runs > 0)
        .map((s) => (
          <Warning key={s.name}>
            {entryOf(catalog ?? null, s.name)?.label ?? s.name} ran out of memory in{' '}
            {runsWord(s.out_of_memory_runs)}, with a limit of {formatBytes(s.memory_limit_bytes)}.
          </Warning>
        ))}
    </Stack>
  );
}
