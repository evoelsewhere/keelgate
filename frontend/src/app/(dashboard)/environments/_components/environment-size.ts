/**
 * @tier 3 — environments-scoped. The size maths of the environment wizard. Sizes are quantity
 * strings such as "4Gi" on the wire and plain cores and GiB here. The fit of a size follows the
 * API's own check, so that what the form refuses is what a save would refuse.
 */

import type { EnvironmentSize, EnvironmentSizeReport } from '@keelgate/shared/api';

export type SizeKey = keyof EnvironmentSize;

export const SIZE_FIELDS: { key: SizeKey; label: string; purpose: string }[] = [
  { key: 'cpu', label: 'CPU', purpose: 'More cores make builds and tests faster.' },
  { key: 'memory', label: 'Memory', purpose: 'Large builds need more memory.' },
  { key: 'disk', label: 'Local disk', purpose: 'Space for dependencies and build outputs.' },
];

export const UNIT: Record<SizeKey, string> = { cpu: 'cores', memory: 'GB', disk: 'GB' };

export type PresetName = EnvironmentSizeReport['presets'][number]['name'];
export type Preset = PresetName | 'custom';

/** The raw Custom inputs, in cores and GiB. */
export type CustomSize = Record<SizeKey, string>;

/** A preset, plus the Custom values typed so far. */
export interface SizeChoice {
  preset: Preset;
  custom: CustomSize;
  /** The saved size and its Custom values. An untouched Custom field sends the saved quantity unchanged. */
  saved?: { size: EnvironmentSize; custom: CustomSize };
}

export type Amounts = Record<SizeKey, number>;

const GIB = 2 ** 30;
const BINARY: Record<string, number> = {
  Ki: 2 ** -20,
  Mi: 2 ** -10,
  Gi: 1,
  Ti: 2 ** 10,
  Pi: 2 ** 20,
  Ei: 2 ** 30,
};
const DECIMAL: Record<string, number> = { k: 1e3, M: 1e6, G: 1e9, T: 1e12, P: 1e15, E: 1e18 };

/** A quantity as cores ("500m" is 0.5) or GiB ("512Mi" is 0.5). NaN when it does not parse. */
export function toAmount(key: SizeKey, quantity: string): number {
  const match = /^\s*([0-9]*\.?[0-9]+(?:[eE][+-]?[0-9]+)?)\s*([a-zA-Z]*)\s*$/.exec(quantity);
  if (!match) return Number.NaN;
  const n = Number(match[1]);
  const unit = match[2] ?? '';
  if (key === 'cpu') return unit === 'm' ? n / 1000 : unit === '' ? n : Number.NaN;
  if (unit in BINARY) return n * BINARY[unit]!;
  if (unit in DECIMAL) return (n * DECIMAL[unit]!) / GIB;
  return unit === '' ? n / GIB : Number.NaN;
}

// Amounts keep full precision, and only what is shown is rounded.
const round = (n: number) => Math.round(n * 100) / 100;

const same = (a: number, b: number) => Math.abs(a - b) < 1e-9;

export const withUnit = (key: SizeKey, n: number) =>
  key === 'cpu' ? `${round(n)} ${round(n) === 1 ? 'core' : 'cores'}` : `${round(n)} GB`;

/** Bytes for people: "512 MB", "1.5 GB". */
export function formatBytes(bytes: number): string {
  if (bytes > 0 && bytes < GIB) return `${Math.round(bytes / 2 ** 20)} MB`;
  return `${Math.round((bytes / GIB) * 10) / 10} GB`;
}

/** A size as one line, e.g. "2 CPU, 4 GB, 10 GB disk". */
export const sizeLine = ({ cpu, memory, disk }: Amounts) =>
  `${round(cpu)} CPU, ${round(memory)} GB, ${round(disk)} GB disk`;

export function amounts(size: EnvironmentSize): Amounts {
  return {
    cpu: toAmount('cpu', size.cpu),
    memory: toAmount('memory', size.memory),
    disk: toAmount('disk', size.disk),
  };
}

const sameSize = (a: Amounts, b: Amounts) => SIZE_FIELDS.every(({ key }) => same(a[key], b[key]));

/** The preset that is the platform's default size, if one is. */
export function defaultPreset(report: EnvironmentSizeReport): PresetName | undefined {
  const values = amounts(report.default);
  return report.presets.find((p) => sameSize(amounts(p.size), values))?.name;
}

/**
 * The preset a saved size matches exactly, or Custom holding its values. A new environment
 * starts on the platform's default. A saved quantity the wizard cannot read shows as an empty
 * field and is sent back unchanged.
 */
export function sizeChoiceFor(
  size: EnvironmentSize | undefined,
  report: EnvironmentSizeReport,
): SizeChoice {
  const values = amounts(size ?? report.default);
  const shown = (n: number) => (Number.isFinite(n) ? String(round(n)) : '');
  const custom: CustomSize = {
    cpu: shown(values.cpu),
    memory: shown(values.memory),
    disk: shown(values.disk),
  };
  const match = report.presets.find((p) => sameSize(amounts(p.size), values))?.name;
  return {
    preset: match ?? 'custom',
    custom,
    saved: { size: size ?? report.default, custom: { ...custom } },
  };
}

/** Whether a Custom field still holds the saved value. */
const untouched = (choice: SizeChoice, key: SizeKey) =>
  choice.saved !== undefined && choice.custom[key] === choice.saved.custom[key];

/** The size to send. A preset sends its own quantities, and an empty Custom field takes the default. */
export function sizeRequest(choice: SizeChoice, report: EnvironmentSizeReport): EnvironmentSize {
  const preset = report.presets.find((p) => p.name === choice.preset);
  if (preset) return preset.size;
  const quantity = (key: SizeKey) => {
    if (untouched(choice, key)) return choice.saved!.size[key];
    const value = choice.custom[key].trim();
    if (key === 'cpu' || !value) return value;
    return `${value}Gi`;
  };
  return { cpu: quantity('cpu'), memory: quantity('memory'), disk: quantity('disk') };
}

/** The size a choice stands for, an empty Custom field being the platform's default. */
export function chosenAmounts(choice: SizeChoice, report: EnvironmentSizeReport): Amounts {
  const size = sizeRequest(choice, report);
  const fallback = amounts(report.default);
  const out = amounts(size);
  for (const { key } of SIZE_FIELDS) if (!Number.isFinite(out[key])) out[key] = fallback[key];
  return out;
}

/** The field error for one Custom value, or undefined. The software's memory counts in. */
export function customError(
  choice: SizeChoice,
  report: EnvironmentSizeReport,
  key: SizeKey,
  softwareBytes = 0,
) {
  if (choice.preset !== 'custom') return undefined;
  const raw = choice.custom[key].trim();
  if (!raw) return undefined;
  const kept = untouched(choice, key);
  const n = kept ? toAmount(key, choice.saved!.size[key]) : Number(raw);
  // The agents service checks a saved quantity the wizard cannot read.
  if (kept && !Number.isFinite(n)) return undefined;
  if (!Number.isFinite(n) || n <= 0) return 'Enter a number greater than 0.';
  const max = toAmount(key, report.max[key]);
  const label = SIZE_FIELDS.find((f) => f.key === key)?.label ?? key;
  const extra = key === 'memory' ? softwareBytes / GIB : 0;
  if (n + extra <= max) return undefined;
  if (extra > 0 && n <= max) {
    return `With its software this needs ${withUnit(key, n + extra)}, and at most ${withUnit(key, max)} fit.`;
  }
  return `${label} can be at most ${withUnit(key, max)}.`;
}

/** Why a size with its software cannot run, or null when it can. */
export function misfit(
  size: Amounts,
  softwareBytes: number,
  report: EnvironmentSizeReport,
): string | null {
  const max = amounts(report.max);
  const { server } = report;
  const reasons: string[] = [];
  if (size.cpu > max.cpu + 1e-9) {
    const where =
      server.known && same(max.cpu, server.cpus) ? 'this server has' : 'the largest size is';
    reasons.push(`Needs ${round(size.cpu)} CPUs, and ${where} ${round(max.cpu)}.`);
  }
  const memory = size.memory + softwareBytes / GIB;
  if (memory > max.memory + 1e-9) {
    const what = softwareBytes > 0 ? 'memory with its software' : 'memory';
    reasons.push(
      `Needs ${formatBytes(memory * GIB)} of ${what}, and the largest size is ${formatBytes(max.memory * GIB)}.`,
    );
  }
  if (size.disk > max.disk + 1e-9) {
    reasons.push(`Needs ${round(size.disk)} GB of disk, and the largest size is ${round(max.disk)}.`);
  }
  return reasons.length > 0 ? reasons.join(' ') : null;
}

/** Why a preset cannot be chosen with this software, or null when it can. */
export function presetProblem(
  preset: EnvironmentSizeReport['presets'][number],
  softwareBytes: number,
  report: EnvironmentSizeReport,
): string | null {
  if (!preset.fits) return preset.reason;
  return misfit(amounts(preset.size), softwareBytes, report);
}

/** The memory one run of a size takes: the sandbox, its software and the agent's own container. */
export const runBytes = (
  memory: number,
  softwareBytes: number,
  report: EnvironmentSizeReport,
) => memory * GIB + softwareBytes + report.server.agent_container_bytes;

/** How many runs of a size fit at once, or null while the server's figures are not known. */
export function atOnce(
  memory: number,
  softwareBytes: number,
  report: EnvironmentSizeReport,
): number | null {
  const { server } = report;
  const each = runBytes(memory, softwareBytes, report);
  if (!server.known || !(each > 0)) return null;
  return Math.floor(server.agent_memory_bytes / each);
}

export const atOnceWords = (n: number) => (n === 0 ? 'none at once' : `about ${n} at once`);

/** Whether the chosen size cannot be saved with this software. */
export function sizeInvalid(
  choice: SizeChoice,
  report: EnvironmentSizeReport,
  softwareBytes = 0,
) {
  if (choice.preset === 'custom') {
    const fields = SIZE_FIELDS.some(
      ({ key }) => customError(choice, report, key, softwareBytes) !== undefined,
    );
    if (fields) return true;
  }
  return misfit(chosenAmounts(choice, report), softwareBytes, report) !== null;
}

/**
 * The preset a template asks for, or the largest smaller one that fits with its software. The one
 * asked for when none does, so that the size step says why.
 */
export function templatePreset(
  wanted: PresetName,
  softwareBytes: number,
  report: EnvironmentSizeReport,
): PresetName {
  const upTo = report.presets.findIndex((p) => p.name === wanted);
  const fitting = report.presets
    .slice(0, upTo + 1)
    .filter((p) => presetProblem(p, softwareBytes, report) === null);
  return fitting.at(-1)?.name ?? wanted;
}
