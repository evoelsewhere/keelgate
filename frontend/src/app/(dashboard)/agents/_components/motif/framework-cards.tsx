'use client';

/** @tier 3 — agents-scoped motif: shared between the builder wizard and the detail Configuration tab. */

import { RadioGroup, RadioGroupItem, Stack } from '@keelgate/hades';
import { OptionRow } from '@keelgate/components';
import { AGENT_FRAMEWORKS, FRAMEWORK_LABELS } from '@keelgate/shared/agent-frameworks';
import type { AgentFramework } from '@keelgate/shared/api';

export { FRAMEWORK_LABELS };

export function FrameworkCards({
  value,
  onChange,
  disabled = false,
}: {
  value: AgentFramework;
  onChange: (v: AgentFramework) => void;
  /** Read-only, for callers who may not change the agent. */
  disabled?: boolean;
}) {
  return (
    <RadioGroup
      value={value}
      onValueChange={(v) => onChange(v as AgentFramework)}
      aria-label="Framework"
    >
      <Stack gap="snug">
        {AGENT_FRAMEWORKS.map((f) => (
          <OptionRow
            key={f.id}
            title={f.label}
            detail={f.description}
            selected={value === f.id}
            disabled={disabled}
            onSelect={() => onChange(f.id)}
            control={<RadioGroupItem value={f.id} aria-label={f.label} disabled={disabled} />}
          />
        ))}
      </Stack>
    </RadioGroup>
  );
}
