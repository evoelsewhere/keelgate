'use client';

/** @tier 3 — agents-scoped. Whether people may choose the model of one run, in the builder and the Configure dialog. */

import { SegmentedControl, Stack, Text } from '@keelgate/hades';
import { ScrollRow } from '@keelgate/components';
import type { RunModelChoice } from '@keelgate/shared/api';

export const RUN_MODEL_CHOICE_LABEL = 'Model for a run';

export const RUN_MODEL_CHOICES: Record<RunModelChoice, string> = {
  allowed: 'People may choose',
  fixed: 'Always this model',
};

export function RunModelChoiceField({
  value,
  onChange,
}: {
  value: RunModelChoice;
  onChange: (value: RunModelChoice) => void;
}) {
  return (
    <Stack gap="snug">
      <Text as="span" size="caption" weight="heavy" color="muted">
        {RUN_MODEL_CHOICE_LABEL}
      </Text>
      <ScrollRow>
        <SegmentedControl
          aria-label="People may choose the model of a run"
          value={value}
          onChange={(next) => onChange(next as RunModelChoice)}
          options={[
            { value: 'allowed', label: RUN_MODEL_CHOICES.allowed },
            { value: 'fixed', label: RUN_MODEL_CHOICES.fixed },
          ]}
        />
      </ScrollRow>
      <Text size="caption" color="subtle">
        {value === 'allowed'
          ? 'Someone starting a run may give it another model or effort that they may use themselves. The agent’s budget and guardrails still apply.'
          : 'Every run takes this model and effort.'}
      </Text>
    </Stack>
  );
}
