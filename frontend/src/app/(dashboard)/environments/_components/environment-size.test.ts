import { describe, expect, it } from 'vitest';
import type { EnvironmentSizeReport } from '@keelgate/shared/api';
import {
  atOnce,
  customError,
  defaultPreset,
  formatBytes,
  misfit,
  presetProblem,
  sizeChoiceFor,
  sizeInvalid,
  sizeRequest,
  templatePreset,
  toAmount,
} from './environment-size';
import { MOCK_SIZE_REPORT, UNKNOWN_SIZE_REPORT } from './software-mock-data';

const GIB = 2 ** 30;

/** A largest size of 8 CPU, 16 GB and 50 GB. */
const SIZES: EnvironmentSizeReport = {
  ...MOCK_SIZE_REPORT,
  max: { cpu: '8', memory: '16Gi', disk: '50Gi' },
};
const [SMALL, MEDIUM, LARGE] = MOCK_SIZE_REPORT.presets;

describe('toAmount', () => {
  it.each([
    ['cpu', '2', 2],
    ['cpu', '500m', 0.5],
    ['memory', '4Gi', 4],
    ['memory', '512Mi', 0.5],
    ['disk', '1Ti', 1024],
    ['memory', '2G', 2e9 / 2 ** 30],
  ] as const)('reads %s %s as %d', (key, quantity, amount) => {
    expect(toAmount(key, quantity)).toBeCloseTo(amount);
  });

  it('does not read a value it does not understand', () => {
    expect(toAmount('memory', 'lots')).toBeNaN();
    expect(toAmount('cpu', '2Gi')).toBeNaN();
  });
});

describe('sizeChoiceFor', () => {
  it('starts a new environment on the default preset', () => {
    expect(sizeChoiceFor(undefined, SIZES).preset).toBe('medium');
    expect(defaultPreset(SIZES)).toBe('medium');
  });

  it('matches a saved size to its preset, in any unit', () => {
    expect(sizeChoiceFor({ cpu: '4', memory: '8192Mi', disk: '20Gi' }, SIZES).preset).toBe(
      'large',
    );
    expect(sizeChoiceFor({ cpu: '1', memory: '2Gi', disk: '5Gi' }, SIZES).preset).toBe('small');
  });

  it('holds any other size as Custom', () => {
    expect(sizeChoiceFor({ cpu: '3', memory: '6Gi', disk: '20Gi' }, SIZES)).toMatchObject({
      preset: 'custom',
      custom: { cpu: '3', memory: '6', disk: '20' },
    });
  });
});

describe('customError', () => {
  const custom = (cpu: string) => ({
    preset: 'custom' as const,
    custom: { cpu, memory: '4', disk: '10' },
  });

  it('accepts an empty or valid value', () => {
    expect(customError(custom(''), SIZES, 'cpu')).toBeUndefined();
    expect(customError(custom('8'), SIZES, 'cpu')).toBeUndefined();
  });

  it('rejects zero, text and values above the maximum', () => {
    expect(customError(custom('0'), SIZES, 'cpu')).toBe('Enter a number greater than 0.');
    expect(customError(custom('abc'), SIZES, 'cpu')).toBe('Enter a number greater than 0.');
    expect(customError(custom('9'), SIZES, 'cpu')).toBe('CPU can be at most 8 cores.');
  });
});

describe('sizeRequest', () => {
  const choice = sizeChoiceFor(undefined, SIZES);

  it('sends a preset with its own quantities', () => {
    expect(sizeRequest(choice, SIZES)).toEqual(MEDIUM!.size);
    expect(sizeRequest({ ...choice, preset: 'large' }, SIZES)).toEqual(LARGE!.size);
  });

  it('sends Custom in Gi, and leaves an empty Custom field to the default', () => {
    expect(
      sizeRequest({ preset: 'custom', custom: { cpu: ' 4 ', memory: '', disk: '20' } }, SIZES),
    ).toEqual({ cpu: '4', memory: '', disk: '20Gi' });
  });
});

describe('saved sizes', () => {
  const saved = { cpu: '333m', memory: '1000Mi', disk: '3G' };

  it('sends a saved size unchanged until a field is edited', () => {
    const choice = sizeChoiceFor(saved, SIZES);
    expect(sizeRequest(choice, SIZES)).toEqual(saved);
    expect(sizeRequest({ ...choice, custom: { ...choice.custom, cpu: '2' } }, SIZES)).toEqual({
      ...saved,
      cpu: '2',
    });
  });

  it('checks an untouched field by its saved quantity', () => {
    const sizes = { default: SIZES.default, max: { cpu: '8', memory: '1000Mi', disk: '50Gi' } };
    const choice = sizeChoiceFor(saved, sizes);
    expect(customError(choice, sizes, 'memory')).toBeUndefined();
    expect(
      customError({ ...choice, custom: { ...choice.custom, memory: '1' } }, sizes, 'memory'),
    ).toBe('Memory can be at most 0.98 GB.');
  });
});

describe('precision', () => {
  it('reads exponents and large suffixes', () => {
    expect(toAmount('memory', '1e9')).toBeCloseTo(1e9 / 2 ** 30);
    expect(toAmount('disk', '1Pi')).toBe(2 ** 20);
  });

  it('matches a preset only exactly, and sends a near miss unchanged', () => {
    const near = { cpu: '1999m', memory: '4Gi', disk: '10Gi' };
    const choice = sizeChoiceFor(near, SIZES);
    expect(choice.preset).toBe('custom');
    expect(sizeRequest(choice, SIZES)).toEqual(near);
  });

  it('keeps a saved quantity it cannot read without blocking the edit', () => {
    const saved = { cpu: '2', memory: '4Zi', disk: '10Gi' };
    const choice = sizeChoiceFor(saved, SIZES);
    expect(choice.custom.memory).toBe('');
    expect(customError(choice, SIZES, 'memory')).toBeUndefined();
    expect(sizeRequest(choice, SIZES)).toEqual(saved);
  });
});

describe('software in the size', () => {
  const custom = {
    preset: 'custom' as const,
    custom: { cpu: '2', memory: '12', disk: '10' },
  };

  it('writes bytes for people', () => {
    expect(formatBytes(512 * 2 ** 20)).toBe('512 MB');
    expect(formatBytes(1.5 * GIB)).toBe('1.5 GB');
  });

  it('counts the services against the largest size', () => {
    expect(misfit({ cpu: 2, memory: 12, disk: 10 }, 0, MOCK_SIZE_REPORT)).toBeNull();
    expect(misfit({ cpu: 2, memory: 12, disk: 10 }, 2 * GIB, MOCK_SIZE_REPORT)).toBe(
      'Needs 14 GB of memory with its software, and the largest size is 13 GB.',
    );
    expect(customError(custom, MOCK_SIZE_REPORT, 'memory', 2 * GIB)).toBe(
      'With its software this needs 14 GB, and at most 13 GB fit.',
    );
    expect(sizeInvalid(custom, MOCK_SIZE_REPORT, 2 * GIB)).toBe(true);
    expect(sizeInvalid(custom, MOCK_SIZE_REPORT, GIB)).toBe(false);
  });

  it('names the server when its CPUs are the limit', () => {
    expect(misfit({ cpu: 16, memory: 1, disk: 1 }, 0, MOCK_SIZE_REPORT)).toBe(
      'Needs 16 CPUs, and this server has 12.',
    );
  });

  it('refuses a preset that no longer fits with its software', () => {
    expect(presetProblem(LARGE!, 0, MOCK_SIZE_REPORT)).toBeNull();
    expect(presetProblem(LARGE!, 6 * GIB, MOCK_SIZE_REPORT)).toContain('with its software');
    const xLarge = MOCK_SIZE_REPORT.presets[3]!;
    expect(presetProblem(xLarge, 0, MOCK_SIZE_REPORT)).toBe(xLarge.reason);
  });

  it('counts how many runs fit, each with its software and agent', () => {
    // 14 GB for agents: 2 sandbox, 1 of services and 1 of agent are 4 GB a run.
    expect(atOnce(2, GIB, MOCK_SIZE_REPORT)).toBe(3);
    expect(atOnce(16, 0, MOCK_SIZE_REPORT)).toBe(0);
    expect(atOnce(2, 0, UNKNOWN_SIZE_REPORT)).toBeNull();
  });

  it('takes a smaller preset when the template’s does not fit', () => {
    expect(templatePreset('large', 0, MOCK_SIZE_REPORT)).toBe('large');
    expect(templatePreset('large', 6 * GIB, MOCK_SIZE_REPORT)).toBe('medium');
    expect(templatePreset('small', 100 * GIB, MOCK_SIZE_REPORT)).toBe(SMALL!.name);
  });
});
