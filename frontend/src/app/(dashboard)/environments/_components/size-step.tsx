'use client';

/**
 * @tier 3 — environments-scoped. The wizard's Size step: what the server has, the presets with why
 * one does not fit, a size of one's own, the memory of each service and how many runs fit.
 */

import {
  FormField,
  Grid,
  Input,
  NativeSelect,
  RadioGroup,
  RadioGroupItem,
  SectionLabel,
  Stack,
  StatusDot,
  Text,
} from '@keelgate/hades';
import { OptionRow } from '@keelgate/components';
import type {
  EnvironmentSizeReport,
  EnvironmentUsage,
  SoftwareCatalog,
  SoftwareSelection,
} from '@keelgate/shared/api';
import { resolve } from '../_lib/software-rules';
import {
  SIZE_FIELDS,
  UNIT,
  amounts,
  atOnce,
  atOnceWords,
  chosenAmounts,
  customError,
  defaultPreset,
  formatBytes,
  misfit,
  presetProblem,
  runBytes,
  sizeLine,
  toAmount,
  withUnit,
  type Preset,
  type SizeChoice,
  type SizeKey,
} from './environment-size';
import { SizeUsageNote } from './size-usage-note';

const GIB = 2 ** 30;

/** The server's memory as one bar: what the platform keeps, what agents hold, this run, the rest. */
function ServerBar({ report, run }: { report: EnvironmentSizeReport; run: number }) {
  const { server } = report;
  const platform = Math.max(0, server.memory_bytes - server.agent_memory_bytes);
  const used = Math.max(0, server.agent_memory_bytes - server.free_memory_bytes);
  const mine = Math.min(run, server.free_memory_bytes);
  const free = server.free_memory_bytes - mine;
  const over = run > server.free_memory_bytes;
  const parts = [
    { label: 'Platform', bytes: platform, shown: platform, color: 'var(--color-border)' },
    { label: 'Agents in use', bytes: used, shown: used, color: 'var(--color-muted)' },
    { label: 'This size', bytes: run, shown: mine, color: 'var(--color-accent)' },
    { label: 'Free', bytes: free, shown: free, color: 'var(--color-surface-overlay)' },
  ];
  return (
    <Stack gap="snug">
      <Stack
        direction="horizontal"
        gap="none"
        overflow="hidden"
        role="img"
        aria-label={`Server memory: ${parts.map((p) => `${p.label} ${formatBytes(p.bytes)}`).join(', ')}`}
        style={{ height: 8, borderRadius: 999, background: 'var(--color-surface-overlay)', gap: 2 }}
      >
        {parts.map(
          (part) =>
            part.shown > 0 && (
              <Stack
                key={part.label}
                gap="none"
                style={{ flex: `${part.shown} 0 0%`, background: part.color }}
              />
            ),
        )}
      </Stack>
      <Stack direction="horizontal" wrap style={{ columnGap: 16, rowGap: 4 }}>
        {parts
          .filter((part) => part.bytes > 0)
          .map((part) => (
            <Stack key={part.label} direction="horizontal" align="center" gap="tight">
              <Stack
                gap="none"
                aria-hidden
                style={{ width: 8, height: 8, borderRadius: 2, background: part.color }}
              />
              <Text as="span" size="caption" color="muted" tabular>
                {part.label} {formatBytes(part.bytes)}
              </Text>
            </Stack>
          ))}
      </Stack>
      {over && (
        <Stack direction="horizontal" align="center" gap="tight">
          <StatusDot status="degraded" size="sm" />
          <Text as="span" size="caption" color="muted">
            Less is free now than a run of this size needs, so a run waits for room.
          </Text>
        </Stack>
      )}
    </Stack>
  );
}

const DISK_NOTE = {
  enforced: 'The disk size is a limit.',
  not_enforced: 'This server cannot limit disk, so the disk size is not enforced.',
  unknown: 'It is not known yet whether this server enforces the disk size.',
} as const;

/** The limits a service can be given, from its default up. */
const MEMORY_STEPS = [128, 256, 512, 1024, 2048, 4096, 8192];

/** Sets one service's limit, or goes back to its default. */
function withMemory(software: SoftwareSelection[], name: string, memory: string) {
  return software.map((s) => {
    if (s.name !== name) return s;
    const next: SoftwareSelection = { ...s, memory };
    if (!memory) delete next.memory;
    return next;
  });
}

function ServiceMemory({
  software,
  catalog,
  onChange,
  most,
}: {
  software: SoftwareSelection[];
  catalog: SoftwareCatalog | null;
  onChange: (next: SoftwareSelection[]) => void;
  /** The largest size's memory, in bytes. No service is offered more. */
  most: number;
}) {
  const services = resolve(software, catalog).filter((i) => i.entry.kind === 'service');
  if (services.length === 0) return null;
  return (
    <Stack gap="snug">
      <SectionLabel>Memory of each service</SectionLabel>
      <Text size="caption" color="muted">
        Each service has its own limit, on top of the sandbox. Raise one that runs out.
      </Text>
      <Stack gap="tight">
        {services.map(({ entry, selection }) => {
          const least = entry.memory_bytes;
          const saved = selection.memory;
          const options = MEMORY_STEPS.map((mib) => mib * 2 ** 20).filter(
            (b) => b > least && b <= most,
          );
          const own = saved ? toAmount('memory', saved) * GIB : Number.NaN;
          const known = options.includes(own);
          return (
            <Stack
              key={entry.name}
              direction="horizontal"
              align="center"
              justify="between"
              gap="cozy"
            >
              <Text as="span" size="supporting">
                {entry.label}
              </Text>
              <Stack style={{ width: '11rem' }}>
                <NativeSelect
                  aria-label={`${entry.label} memory`}
                  value={saved && own !== least ? saved : ''}
                  onChange={(e) => onChange(withMemory(software, entry.name, e.target.value))}
                >
                  <option value="">{formatBytes(least)} (default)</option>
                  {saved && !known && own !== least && (
                    <option value={saved}>{formatBytes(own)}</option>
                  )}
                  {options.map((bytes) => {
                    const quantity = known && bytes === own ? saved! : `${bytes / 2 ** 20}Mi`;
                    return (
                      <option key={bytes} value={quantity}>
                        {formatBytes(bytes)}
                      </option>
                    );
                  })}
                </NativeSelect>
              </Stack>
            </Stack>
          );
        })}
      </Stack>
    </Stack>
  );
}

export interface SizeStepProps {
  report: EnvironmentSizeReport;
  value: SizeChoice;
  onChange: (next: SizeChoice) => void;
  software: SoftwareSelection[];
  onSoftwareChange: (next: SoftwareSelection[]) => void;
  catalog: SoftwareCatalog | null;
  softwareBytes: number;
  /** What recent runs of the saved environment used. */
  usage: EnvironmentUsage | undefined;
}

export function SizeStep({
  report,
  value,
  onChange,
  software,
  onSoftwareChange,
  catalog,
  softwareBytes,
  usage,
}: SizeStepProps) {
  const { server } = report;
  const chosen = chosenAmounts(value, report);
  const run = runBytes(chosen.memory, softwareBytes, report);
  const fits = atOnce(chosen.memory, softwareBytes, report);
  const problem = misfit(chosen, softwareBytes, report);
  const byDefault = defaultPreset(report);
  const max = (key: SizeKey) => Math.round(toAmount(key, report.max[key]) * 100) / 100;
  const setPreset = (preset: string) => onChange({ ...value, preset: preset as Preset });

  return (
    <Stack gap="relaxed">
      {server.known && (
        <Stack gap="snug">
          <Text size="supporting">
            This server: {server.cpus} CPU, {formatBytes(server.memory_bytes)}. For agents:{' '}
            {formatBytes(server.agent_memory_bytes)}, {formatBytes(server.free_memory_bytes)} free
            now.
          </Text>
          <ServerBar report={report} run={run} />
        </Stack>
      )}

      <Stack gap="snug">
        <SectionLabel>Size of the sandbox</SectionLabel>
        <RadioGroup value={value.preset} onValueChange={setPreset} aria-label="Size preset">
          <Grid cols={{ base: 1, sm: 2 }} gap="snug">
            {report.presets.map((preset) => {
              const why = presetProblem(preset, softwareBytes, report);
              const values = amounts(preset.size);
              const count = atOnce(values.memory, softwareBytes, report);
              // The chosen one stays usable, so that the keyboard can leave it.
              const disabled = why !== null && value.preset !== preset.name;
              return (
                <OptionRow
                  key={preset.name}
                  control={
                    <RadioGroupItem
                      value={preset.name}
                      aria-label={preset.label}
                      disabled={disabled}
                    />
                  }
                  title={preset.name === byDefault ? `${preset.label} (default)` : preset.label}
                  detail={
                    <Stack gap="tight">
                      <Text as="span" size="caption" color="muted">
                        {sizeLine(values)}
                      </Text>
                      <Text as="span" size="caption" color="subtle">
                        {why ?? (count === null ? '' : atOnceWords(count))}
                      </Text>
                    </Stack>
                  }
                  selected={value.preset === preset.name}
                  disabled={disabled}
                  onSelect={() => setPreset(preset.name)}
                />
              );
            })}
            <OptionRow
              control={<RadioGroupItem value="custom" aria-label="Custom" />}
              title="Custom"
              detail="Choose your own values"
              selected={value.preset === 'custom'}
              onSelect={() => setPreset('custom')}
            />
          </Grid>
        </RadioGroup>
        {value.preset === 'custom' && (
          <Grid cols={{ base: 1, sm: 3 }} gap="cozy">
            {SIZE_FIELDS.map((field) => {
              const error = customError(value, report, field.key, softwareBytes);
              return (
                <FormField
                  key={field.key}
                  id={`size-${field.key}`}
                  label={field.label}
                  hint={`${field.purpose} Maximum ${withUnit(field.key, max(field.key))}.`}
                  error={error}
                >
                  <Input
                    id={`size-${field.key}`}
                    type="number"
                    inputMode="decimal"
                    min={0}
                    max={max(field.key)}
                    step={field.key === 'cpu' ? 0.5 : 1}
                    value={value.custom[field.key]}
                    onChange={(e) =>
                      onChange({
                        ...value,
                        custom: { ...value.custom, [field.key]: e.target.value },
                      })
                    }
                    placeholder={String(
                      Math.round(toAmount(field.key, report.default[field.key]) * 100) / 100,
                    )}
                    hasError={error !== undefined}
                    endAdornment={UNIT[field.key]}
                  />
                </FormField>
              );
            })}
          </Grid>
        )}
        <Stack gap="tight" role="status">
          <Text size="supporting">
            Each run takes {formatBytes(run)}: {formatBytes(chosen.memory * GIB)} for the sandbox
            {softwareBytes > 0 && `, ${formatBytes(softwareBytes)} for its services`} and{' '}
            {formatBytes(server.agent_container_bytes)} for the agent.
            {fits !== null && ` That is ${atOnceWords(fits)}.`}
          </Text>
          {problem && (
            <Text size="supporting" role="alert">
              {problem}
            </Text>
          )}
        </Stack>
        <Text size="caption" color="subtle">
          {DISK_NOTE[server.disk_limit]}
        </Text>
      </Stack>

      <ServiceMemory
        software={software}
        catalog={catalog}
        onChange={onSoftwareChange}
        most={toAmount('memory', report.max.memory) * GIB}
      />
      <SizeUsageNote
        usage={usage}
        limitBytes={chosen.memory * GIB}
        catalog={catalog}
        onApply={
          usage?.suggestion && usage.suggestion.size !== value.preset
            ? (suggestion) => setPreset(suggestion.size)
            : undefined
        }
      />
    </Stack>
  );
}
