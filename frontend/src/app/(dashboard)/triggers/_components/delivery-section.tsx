'use client';

/**
 * @tier 3 — triggers-scoped. The Delivery section: everything between a delivery
 * arriving and its run starting. Used by the New trigger wizard's Delivery step
 * and by a stored trigger's Configuration tab.
 *
 * Capacity, overlap and the start timeout are three bounds on one waiting room,
 * so they are configured together: the parallel ceiling says how many may run,
 * the overflow choice says what happens to the rest, and the timeout says how
 * long any of them may wait. Split across two sections, the third bound read as
 * an unrelated setting. A summary sentence checks the three against each other,
 * and the safety switches follow.
 *
 * The caller owns the value and what a change does, and the section's title and
 * intro (the modal's heading, the wizard's step header). Coalescing needs `wait`,
 * so it is shown only under that overflow and ignored under any other.
 */

import { useId, useState } from 'react';
import type { ReactNode } from 'react';
import {
  Button,
  Callout,
  Card,
  CardContent,
  Grid,
  Icon,
  Input,
  RadioGroup,
  SectionLabel,
  Stack,
  Text,
} from '@keelgate/hades';
import { LIMITS } from '../_types';
import {
  DEFAULT_TRIGGER_IDLE_TIMEOUT_SECS,
  idleTimeoutOf,
  triggerIdleTimeoutError,
} from './idle-timeout';
import { AlertOverEditor } from './alert-over-editor';
import type { AlertOverDraft } from './alert-over-editor';
import { CoalesceEditor, coalesceFieldErrors } from './coalesce-editor';
import { DeliveryField, DeliveryRail } from './delivery-field';
import { OverflowOptionCard } from './overflow-option-card';
import { PlainToggleRow } from './plain-toggle-row';
import type { CoalesceDraft } from './coalesce-editor';
import { admissionSummary, savedCoalesce } from './trigger-wizard/wizard-state';
import type { TriggerKind, TriggerOverflow } from './trigger-wizard/types';

/** Every setting of the Delivery section, as one draft. A count field the user has
 * emptied is `NaN`: it is neither a valid number nor a silent 0, and reads as "required". */
export interface DeliveryValue {
  maxParallel: number;
  overflow: TriggerOverflow;
  maxQueueDepth: number;
  timeoutSeconds: number;
  dedupeEnabled: boolean;
  autopauseEnabled: boolean;
  /** Starts a delivery's run once more when the platform cut the first one off. */
  runAgainOnLoss: boolean;
  /** Null takes the install default. So does `NaN`: the switch is on and the field is empty. */
  idleTimeoutSecs: number | null;
  coalesce: CoalesceDraft;
  /** Empty for a trigger that does not follow alerts, or hears none. */
  alertOver: AlertOverDraft;
}

/** What is wrong with each bounded field, worded for the line under it. Same bounds as the API. */
export interface DeliveryErrors {
  queue?: string;
  key?: string;
  window?: string;
  timeout?: string;
  idle?: string;
}

export function deliveryErrors(value: DeliveryValue): DeliveryErrors {
  const { queueDepth, timeout } = LIMITS;
  const coalesce = value.overflow === 'wait' ? coalesceFieldErrors(savedCoalesce(value)) : {};
  const outside = (n: number, min: number, max: number) => !(n >= min && n <= max);
  const idle = triggerIdleTimeoutError(value.idleTimeoutSecs);
  return {
    ...(idle && { idle }),
    ...(value.overflow === 'wait' &&
      outside(value.maxQueueDepth, queueDepth.min, queueDepth.max) && {
        queue: Number.isNaN(value.maxQueueDepth)
          ? 'Queue size is required.'
          : `Queue size must be between ${queueDepth.min} and ${queueDepth.max}.`,
      }),
    ...coalesce,
    ...(outside(value.timeoutSeconds, timeout.min, timeout.max) && {
      timeout: Number.isNaN(value.timeoutSeconds)
        ? 'Time to start is required.'
        : `Time to start must be between ${timeout.min} and ${timeout.max} seconds.`,
    }),
  };
}

/** Why this value cannot be saved yet, if anything: how many fields need fixing. */
export function deliveryBlocker(value: DeliveryValue): string | undefined {
  const count = Object.keys(deliveryErrors(value)).length;
  if (count === 0) return undefined;
  return `Fix ${count} ${count === 1 ? 'value' : 'values'} to save.`;
}

/** Whether two drafts are the same setting, for a section that saves on demand. */
export function sameDelivery(a: DeliveryValue, b: DeliveryValue): boolean {
  return (
    a.maxParallel === b.maxParallel &&
    a.overflow === b.overflow &&
    Object.is(a.maxQueueDepth, b.maxQueueDepth) &&
    Object.is(a.timeoutSeconds, b.timeoutSeconds) &&
    a.dedupeEnabled === b.dedupeEnabled &&
    a.autopauseEnabled === b.autopauseEnabled &&
    a.runAgainOnLoss === b.runAgainOnLoss &&
    a.alertOver === b.alertOver &&
    idleTimeoutOf(a.idleTimeoutSecs) === idleTimeoutOf(b.idleTimeoutSecs) &&
    a.coalesce.enabled === b.coalesce.enabled &&
    (!a.coalesce.enabled ||
      (savedCoalesce(a).key.trim() === savedCoalesce(b).key.trim() &&
        a.coalesce.window.trim() === b.coalesce.window.trim()))
  );
}

interface OverflowOption {
  id: TriggerOverflow;
  label: string;
  description: string;
  /** The kinds this behaviour suits, called out on the card. */
  best: TriggerKind[];
}

const OVERFLOW_OPTIONS: OverflowOption[] = [
  {
    id: 'wait',
    label: 'Wait',
    description: 'Queue them and run them in order as runs finish.',
    best: ['webhook', 'manual'],
  },
  {
    id: 'replace',
    label: 'Replace',
    description: 'Keep only the newest waiting event. Older ones are skipped.',
    best: ['scheduled'],
  },
  {
    id: 'refuse',
    label: 'Refuse',
    // Deliberately not "with 429": only a manual fire has a caller to answer,
    // so the summary below states the outcome for this kind.
    description: "Turn them away. They're recorded as dropped.",
    best: [],
  },
];

/** Why the recommended behaviour suits this kind, under the cards. */
function RecommendationNote({ kind }: { kind: TriggerKind }) {
  if (kind === 'scheduled')
    return (
      <Text size="caption" color="muted">
        <Text as="span" size="caption" weight="emphasis">
          Replace
        </Text>{' '}
        is recommended for scheduled triggers: if a run is still going, only the latest tick needs
        to run next.
      </Text>
    );
  return (
    <Text size="caption" color="muted">
      <Text as="span" size="caption" weight="emphasis">
        Wait
      </Text>{' '}
      {kind === 'manual'
        ? 'is recommended for manual triggers, so a fire that arrives while runs are busy is queued instead of lost.'
        : 'is recommended for webhook triggers, so a burst of events is still handled in full.'}
    </Text>
  );
}

/**
 * A whole-number field that holds what the user typed. The number is `NaN` while the
 * text is empty, so the box can be cleared to type a new value; digits only, because a
 * decimal or exponent typed into a count would be sent as a non-integer. The text
 * re-syncs whenever the external value stops matching it (discard, save, another trigger).
 */
function useWholeNumberText(value: number, commit: (next: number) => void) {
  const format = (n: number) => (Number.isNaN(n) ? '' : String(n));
  const [text, setText] = useState(format(value));
  const parse = (t: string) => (t === '' ? Number.NaN : Number(t));
  const shown = Object.is(parse(text), value) ? text : format(value);
  return {
    text: shown,
    onChange: (raw: string) => {
      const digits = raw.replace(/\D/g, '');
      setText(digits);
      commit(parse(digits));
    },
  };
}

interface DeliverySectionProps {
  value: DeliveryValue;
  onChange: (next: Partial<DeliveryValue>) => void;
  kind: TriggerKind;
  /** An example coalescing key in the trigger's own fields. */
  coalesceKeyExample?: string;
  /** The trigger sends a message: what only a run has is left out. */
  message?: boolean;
  /** The trigger starts on firing alerts, so it can follow them to their end. */
  alerts?: boolean;
  disabled?: boolean;
  /** Rendered under the section, e.g. a stored trigger's save and discard buttons. */
  actions?: ReactNode;
}

export function DeliverySection({
  value,
  onChange,
  kind,
  coalesceKeyExample,
  message = false,
  alerts = false,
  disabled = false,
  actions,
}: DeliverySectionProps) {
  const queueId = useId();
  const timeoutId = useId();
  const errors = deliveryErrors(value);
  const queueText = useWholeNumberText(value.maxQueueDepth, (n) => onChange({ maxQueueDepth: n }));
  const timeoutText = useWholeNumberText(value.timeoutSeconds, (n) =>
    onChange({ timeoutSeconds: n }),
  );
  const idleId = useId();
  const idleOn = value.idleTimeoutSecs !== null;
  const idleText = useWholeNumberText(value.idleTimeoutSecs ?? Number.NaN, (n) =>
    onChange({ idleTimeoutSecs: n }),
  );
  // The summary speaks of the queue, so a bad idle timeout does not hide it.
  const invalid = Object.keys(errors).some((key) => key !== 'idle');
  const { parallel } = LIMITS;
  // What another overflow behaviour turns off.
  const waitOnly = [
    ...(alerts && value.alertOver !== '' ? ['Following alerts'] : []),
    ...(value.coalesce.enabled
      ? [alerts && value.alertOver !== '' ? 'coalescing' : 'Coalescing']
      : []),
  ];
  return (
    <Stack gap="relaxed">
      <Stack gap="relaxed">
        <Stack gap="comfortable">
          <SectionLabel>Capacity</SectionLabel>

          <Stack direction="horizontal" align="center" gap="comfortable">
            <Stack gap="tight" grow minWidth="none">
              <Text as="span" size="supporting" weight="emphasis">
                {message ? 'At the same time' : 'Max parallel runs'}
              </Text>
              <Text as="span" size="caption" color="muted">
                Maximum concurrency is {parallel.max}.
              </Text>
            </Stack>
            <Stack
              direction="horizontal"
              align="center"
              gap="comfortable"
              shrink={false}
              disabled={disabled}
            >
              <Button
                size="icon"
                variant="secondary"
                aria-label="Fewer parallel runs"
                disabled={disabled || value.maxParallel <= parallel.min}
                onClick={() =>
                  onChange({ maxParallel: Math.max(parallel.min, value.maxParallel - 1) })
                }
              >
                <Icon name="minus" size="xs" />
              </Button>
              <Text as="span" size="supporting" mono weight="emphasis" tabular>
                {value.maxParallel}
              </Text>
              <Button
                size="icon"
                variant="secondary"
                aria-label="More parallel runs"
                disabled={disabled || value.maxParallel >= parallel.max}
                onClick={() =>
                  onChange({ maxParallel: Math.min(parallel.max, value.maxParallel + 1) })
                }
              >
                <Icon name="plus" size="xs" />
              </Button>
            </Stack>
          </Stack>
        </Stack>

        <Stack gap="cozy">
          <Stack gap="tight">
            <Text as="span" size="supporting" weight="emphasis">
              When {value.maxParallel} {value.maxParallel === 1 ? 'is' : 'are'} already in progress
            </Text>
            <Text as="span" size="caption" color="muted">
              What happens to new events once that limit is reached.
            </Text>
          </Stack>
          <RadioGroup
            value={value.overflow}
            onValueChange={(v) => onChange({ overflow: v as TriggerOverflow })}
            aria-label="Overflow behaviour"
          >
            <Stack disabled={disabled}>
              <Grid cols={{ base: 1, md: 3 }} gap="cozy">
                {OVERFLOW_OPTIONS.map((o) => (
                  <OverflowOptionCard
                    key={o.id}
                    value={o.id}
                    selected={value.overflow === o.id}
                    disabled={disabled}
                    onSelect={(v) => onChange({ overflow: v as TriggerOverflow })}
                    title={o.label}
                    description={o.description}
                    recommended={o.best.includes(kind)}
                  />
                ))}
              </Grid>
            </Stack>
          </RadioGroup>
          {kind === 'webhook' && value.overflow !== 'wait' && waitOnly.length > 0 && (
            <Callout variant="warning">
              <Text size="caption">
                {waitOnly.join(' and ')} only {waitOnly.length === 1 ? 'works' : 'work'} with Wait.
                Saving with{' '}
                {OVERFLOW_OPTIONS.find((o) => o.id === value.overflow)?.label ?? value.overflow}{' '}
                turns {waitOnly.length === 1 ? 'it' : 'them'} off.
              </Text>
            </Callout>
          )}
          <RecommendationNote kind={kind} />
        </Stack>

        {value.overflow === 'wait' && (
          <DeliveryRail>
            <DeliveryField
              id={queueId}
              label="Queue size"
              hint="Once this many are waiting, the oldest is dropped to make room."
              error={errors.queue}
            >
              <Stack maxWidth="form-field">
                <Input
                  id={queueId}
                  mono
                  disabled={disabled}
                  inputMode="numeric"
                  value={queueText.text}
                  filled={errors.queue ? 'danger' : undefined}
                  aria-invalid={errors.queue ? true : undefined}
                  aria-describedby={errors.queue ? `${queueId}-error` : undefined}
                  onChange={(e) => queueText.onChange(e.target.value)}
                  endAdornment={
                    <Text as="span" size="caption" color="subtle">
                      waiting
                    </Text>
                  }
                />
              </Stack>
            </DeliveryField>
            {/* Coalescing is a webhook feature and needs `wait`; elsewhere it is hidden. */}
            {alerts && !message && (
              <AlertOverEditor
                value={value.alertOver}
                disabled={disabled}
                onChange={(alertOver) => onChange({ alertOver })}
              />
            )}
            {kind === 'webhook' && (
              <CoalesceEditor
                value={savedCoalesce(value)}
                keyFixed={value.alertOver !== ''}
                keyPlaceholder={coalesceKeyExample}
                disabled={disabled}
                onChange={(coalesce) => onChange({ coalesce })}
              />
            )}
          </DeliveryRail>
        )}

        {!message && (
          <>
            <DeliveryField
              id={timeoutId}
              label="Time to start"
              hint="How long one attempt to start the run may take. While the platform cannot answer, a waiting event is tried again for up to a day."
              error={errors.timeout}
            >
              <Stack maxWidth="form-field">
                <Input
                  id={timeoutId}
                  mono
                  disabled={disabled}
                  inputMode="numeric"
                  value={timeoutText.text}
                  filled={errors.timeout ? 'danger' : undefined}
                  aria-invalid={errors.timeout ? true : undefined}
                  aria-describedby={errors.timeout ? `${timeoutId}-error` : undefined}
                  onChange={(e) => timeoutText.onChange(e.target.value)}
                  endAdornment={
                    <Text as="span" size="caption" color="subtle">
                      seconds
                    </Text>
                  }
                />
              </Stack>
            </DeliveryField>

            <Stack gap="cozy">
              <PlainToggleRow
                label="Idle timeout"
                description="How long an idle run this trigger starts stays open. Off takes the platform default."
                checked={idleOn}
                disabled={disabled}
                onChange={(on) =>
                  onChange({ idleTimeoutSecs: on ? DEFAULT_TRIGGER_IDLE_TIMEOUT_SECS : null })
                }
              />
              {idleOn && (
                <DeliveryRail>
                  <DeliveryField
                    id={idleId}
                    label="Idle timeout in seconds"
                    hint="Left empty, it takes the platform default."
                    error={errors.idle}
                  >
                    <Stack maxWidth="form-field">
                      <Input
                        id={idleId}
                        mono
                        disabled={disabled}
                        inputMode="numeric"
                        value={idleText.text}
                        filled={errors.idle ? 'danger' : undefined}
                        aria-invalid={errors.idle ? true : undefined}
                        aria-describedby={errors.idle ? `${idleId}-error` : undefined}
                        onChange={(e) => idleText.onChange(e.target.value)}
                        endAdornment={
                          <Text as="span" size="caption" color="subtle">
                            seconds
                          </Text>
                        }
                      />
                    </Stack>
                  </DeliveryField>
                </DeliveryRail>
              )}
            </Stack>
          </>
        )}
      </Stack>

      {/* All three bounds in one sentence, which is the only place they can be
          checked against each other. */}
      <Stack gap="comfortable">
        <SectionLabel>Summary</SectionLabel>
        <Card subtle border="none">
          <CardContent padded compact>
            <Stack direction="horizontal" gap="cozy" align="start">
              <Icon name="sparkles" size="sm" color="muted" label="" shrink />
              <Text size="supporting">
                {invalid
                  ? 'Fix the errors above to see what these settings do.'
                  : admissionSummary(value, kind).map((seg, i) =>
                      seg.strong ? (
                        <Text key={i} as="span" size="supporting" weight="emphasis">
                          {seg.text}
                        </Text>
                      ) : (
                        seg.text
                      ),
                    )}
              </Text>
            </Stack>
          </CardContent>
        </Card>
      </Stack>

      <Stack gap="comfortable">
        <SectionLabel>Safety</SectionLabel>
        <Stack gap="cozy">
          <PlainToggleRow
            label="Suppress duplicates"
            description="Ignore an event that replays one already processed."
            checked={value.dedupeEnabled}
            disabled={disabled}
            onChange={(next) => onChange({ dedupeEnabled: next })}
          />
          <PlainToggleRow
            label="Auto-pause on repeated failure"
            description="Turn the trigger off after 10 failed deliveries in a row."
            checked={value.autopauseEnabled}
            disabled={disabled}
            onChange={(next) => onChange({ autopauseEnabled: next })}
          />
          {!message && (
            <PlainToggleRow
              label="Run again once if the platform cuts a run off"
              description="Start a second run when the first lost its container or sandbox. It begins from the start, so work already pushed or commented can be done twice."
              checked={value.runAgainOnLoss}
              disabled={disabled}
              onChange={(next) => onChange({ runAgainOnLoss: next })}
            />
          )}
        </Stack>
      </Stack>
      {actions}
    </Stack>
  );
}
