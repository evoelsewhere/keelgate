'use client';

/**
 * @tier 3 · triggers-scoped. What a trigger on firing alerts does with the rest of
 * an alert: a toggle, then the choice for its end. Used by the Delivery section.
 */

import { Grid, RadioGroup, Stack, Text } from '@keelgate/hades';
import type { TriggerAlertOver } from '../_types';
import { OverflowOptionCard } from './overflow-option-card';
import { PlainToggleRow } from './plain-toggle-row';

/** Empty hears only the fires, and starts a run for each. */
export type AlertOverDraft = TriggerAlertOver | '';

const OPTIONS: { id: TriggerAlertOver; label: string; description: string }[] = [
  {
    id: 'tell',
    label: 'Tell the run',
    description: 'The open run of the alert hears that it is over, and decides what is left to do.',
  },
  {
    id: 'cancel',
    label: 'Cancel what waits',
    description: 'If the alert ends before its run starts, no run starts. A working run is told.',
  },
  {
    id: 'ignore',
    label: 'Ignore',
    description: 'The end is recorded, and nothing else happens.',
  },
];

/** The choice in words, for the review step. */
export function alertOverLabel(value: AlertOverDraft): string {
  return OPTIONS.find((o) => o.id === value)?.label ?? 'Not followed';
}

interface AlertOverEditorProps {
  value: AlertOverDraft;
  onChange: (next: AlertOverDraft) => void;
  disabled?: boolean;
}

export function AlertOverEditor({ value, onChange, disabled = false }: AlertOverEditorProps) {
  return (
    <Stack gap="comfortable">
      <PlainToggleRow
        label="Follow each alert to its end"
        description="A repeat of an alert goes to its open run. Off, each repeat starts a run of its own, and nobody hears that the alert is over."
        checked={value !== ''}
        onChange={(on) => onChange(on ? 'tell' : '')}
        disabled={disabled}
      />
      {value !== '' && (
        <Stack gap="cozy">
          <Text as="span" size="supporting" weight="emphasis">
            When the alert is over
          </Text>
          <RadioGroup
            value={value}
            onValueChange={(v) => onChange(v as TriggerAlertOver)}
            aria-label="When the alert is over"
          >
            <Stack disabled={disabled}>
              <Grid cols={{ base: 1, md: 3 }} gap="cozy">
                {OPTIONS.map((o) => (
                  <OverflowOptionCard
                    key={o.id}
                    value={o.id}
                    selected={value === o.id}
                    disabled={disabled}
                    onSelect={(v) => onChange(v as TriggerAlertOver)}
                    title={o.label}
                    description={o.description}
                    recommended={o.id === 'tell'}
                  />
                ))}
              </Grid>
            </Stack>
          </RadioGroup>
        </Stack>
      )}
    </Stack>
  );
}
