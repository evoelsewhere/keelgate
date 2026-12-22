'use client';

/** @tier 3 — agents-scoped motif: shared between the builder wizard and the detail Configuration tab. */

import {
  Button,
  ButtonGroup,
  Card,
  CardContent,
  Input,
  Separator,
  Stack,
  Text,
  Toggle,
} from '@keelgate/hades';
import {
  LOOP_GUARDRAIL_DEFAULTS,
  loopGuardrailErrors,
  type LoopGuardrailValues,
} from '../../_types';

export interface GuardrailValues extends LoopGuardrailValues {
  agentBudgetOn: boolean;
  agentBudgetUsd: string;
  agentBudgetCadence: 'weekly' | 'monthly';
  runBudgetOn: boolean;
  runBudgetUsd: string;
  capacity: string;
}

/** One limit: its switch, what it is, and its values; on a phone the values go under the text. */
export function GuardrailRow({
  on,
  onToggle,
  title,
  desc,
  error,
  disabled = false,
  children,
}: {
  on: boolean;
  /** Left out for a limit that cannot be turned off, which then has no switch. */
  onToggle?: (on: boolean) => void;
  title: string;
  desc: string;
  error?: string | undefined;
  /** Read-only, for callers who may not change the agent. */
  disabled?: boolean;
  children?: React.ReactNode;
}) {
  return (
    <Stack direction="horizontal" align="start" gap="cozy" paddingBlock="cozy">
      {/* The switch's width, so a row without one lines up with the rest. */}
      <Stack shrink={false} style={{ width: '2.25rem' }}>
        {onToggle && (
          <Toggle checked={on} onChange={onToggle} aria-label={title} disabled={disabled} />
        )}
      </Stack>
      <Stack grow gap="snug" minWidth="none" disabled={!on}>
        <Stack direction={{ base: 'vertical', md: 'horizontal' }} gap="snug">
          <Stack grow gap="tight" minWidth="none">
            <Text as="span" size="supporting" weight="emphasis">
              {title}
            </Text>
            <Text size="caption" color="muted">
              {desc}
            </Text>
          </Stack>
          {children}
        </Stack>
        {error && (
          <Text size="caption" color="status-error" role="alert">
            {error}
          </Text>
        )}
      </Stack>
    </Stack>
  );
}

export function GuardrailsFields({
  values,
  onChange,
  disabled = false,
}: {
  values: GuardrailValues;
  onChange: <K extends keyof GuardrailValues>(key: K, value: GuardrailValues[K]) => void;
  /** Read-only, for callers who may not change the agent. */
  disabled?: boolean;
}) {
  const loopErrors = loopGuardrailErrors(values);
  return (
    <Stack gap="snug">
      <Text size="caption" color="muted">
        A budget that is off sets no cap. A loop limit that is off takes the platform default.
      </Text>
      <Card>
        <CardContent padded compact>
          <GuardrailRow
            disabled={disabled}
            on={values.agentBudgetOn}
            onToggle={(on) => onChange('agentBudgetOn', on)}
            title="Agent budget"
            desc="Total spend cap per period."
          >
            <Stack direction="horizontal" align="center" gap="snug" shrink={false} wrap>
              <Stack maxWidth="form-field-sm">
                <Input
                  disabled={disabled}
                  mono
                  compact
                  inputMode="decimal"
                  startAdornment="$"
                  value={values.agentBudgetUsd}
                  onChange={(e) => onChange('agentBudgetUsd', e.target.value)}
                  aria-label="Agent budget in USD"
                />
              </Stack>
              <ButtonGroup>
                <Button
                  disabled={disabled}
                  variant="outline-muted"
                  size="sm"
                  selected={values.agentBudgetCadence === 'weekly'}
                  onClick={() => onChange('agentBudgetCadence', 'weekly')}
                >
                  Weekly
                </Button>
                <Button
                  disabled={disabled}
                  variant="outline-muted"
                  size="sm"
                  selected={values.agentBudgetCadence === 'monthly'}
                  onClick={() => onChange('agentBudgetCadence', 'monthly')}
                >
                  Monthly
                </Button>
              </ButtonGroup>
            </Stack>
          </GuardrailRow>
          <Separator />

          <GuardrailRow
            disabled={disabled}
            on={values.runBudgetOn}
            onToggle={(on) => onChange('runBudgetOn', on)}
            title="Run budget"
            desc="Most a single run may spend."
          >
            <Stack direction="horizontal" align="center" gap="snug" shrink={false}>
              <Stack maxWidth="form-field-sm">
                <Input
                  disabled={disabled}
                  mono
                  compact
                  inputMode="decimal"
                  startAdornment="$"
                  value={values.runBudgetUsd}
                  onChange={(e) => onChange('runBudgetUsd', e.target.value)}
                  aria-label="Run budget in USD"
                />
              </Stack>
            </Stack>
          </GuardrailRow>
          <Separator />

          <GuardrailRow on title="Capacity" desc="Most runs at the same time.">
            <Stack direction="horizontal" align="center" gap="snug" shrink={false}>
              <Stack maxWidth="form-field-sm">
                <Input
                  disabled={disabled}
                  mono
                  compact
                  inputMode="numeric"
                  value={values.capacity}
                  onChange={(e) => onChange('capacity', e.target.value)}
                  aria-label="Max concurrent runs"
                />
              </Stack>
              <Text as="span" size="caption" color="subtle">
                runs
              </Text>
            </Stack>
          </GuardrailRow>
          <Separator />

          <LoopThresholdRow
            disabled={disabled}
            title="Repeated calls"
            desc="Same tool call, same input and result, in a row."
            toggle="repeatedCallOn"
            warn="repeatedCallWarn"
            pause="repeatedCallPause"
            error={loopErrors.repeatedCall}
            values={values}
            onChange={onChange}
          />
          <Separator />
          <LoopThresholdRow
            disabled={disabled}
            title="Wait loops"
            desc="Waits re-armed with no progress in between."
            toggle="waitRearmOn"
            warn="waitRearmWarn"
            pause="waitRearmPause"
            error={loopErrors.waitRearm}
            values={values}
            onChange={onChange}
          />
        </CardContent>
      </Card>
    </Stack>
  );
}

/**
 * One loop-guard threshold pair: keelgate warns the agent at the first number and
 * pauses the run at the second. The guard always runs; switched off, the agent
 * type takes the platform defaults, which the disabled inputs show.
 */
function LoopThresholdRow({
  title,
  desc,
  toggle,
  warn,
  pause,
  error,
  values,
  onChange,
  disabled,
}: {
  title: string;
  desc: string;
  toggle: 'repeatedCallOn' | 'waitRearmOn';
  warn: 'repeatedCallWarn' | 'waitRearmWarn';
  pause: 'repeatedCallPause' | 'waitRearmPause';
  error?: string;
  values: GuardrailValues;
  onChange: <K extends keyof GuardrailValues>(key: K, value: GuardrailValues[K]) => void;
  disabled: boolean;
}) {
  const setOn = (on: boolean) => {
    onChange(toggle, on);
    if (!on) {
      onChange(warn, String(LOOP_GUARDRAIL_DEFAULTS[warn]));
      onChange(pause, String(LOOP_GUARDRAIL_DEFAULTS[pause]));
    }
  };
  const input = (key: typeof warn | typeof pause, label: string) => (
    <Stack direction="horizontal" align="center" justify="end" gap="snug">
      <Text as="span" size="micro" color="subtle">
        {label}
      </Text>
      <Stack maxWidth="form-field-sm">
        <Input
          disabled={disabled}
          mono
          compact
          inputMode="numeric"
          hasError={Boolean(error)}
          value={values[key]}
          onChange={(e) => onChange(key, e.target.value)}
          aria-label={`${title}: ${label.toLowerCase()}`}
        />
      </Stack>
    </Stack>
  );
  return (
    <GuardrailRow
      disabled={disabled}
      on={values[toggle]}
      onToggle={setOn}
      title={title}
      desc={desc}
      error={error}
    >
      {/* Sized to its content, so the inputs start where the other rows' do when they wrap below. */}
      <Stack direction="horizontal" shrink={false}>
        <Stack gap="snug">
          {input(warn, 'Warn after')}
          {input(pause, 'Pause after')}
        </Stack>
      </Stack>
    </GuardrailRow>
  );
}
