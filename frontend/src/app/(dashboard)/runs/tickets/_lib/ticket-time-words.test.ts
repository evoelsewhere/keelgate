import { describe, expect, it } from 'vitest';
import {
  BUILDER,
  agentTime,
  buildFlagged,
  buildOneRun,
  buildTime,
} from '../_components/ticket-time-mock-data';
import {
  agentTimeWords,
  countedWords,
  flagWords,
  shareWords,
  timeParts,
  timeWords,
  wallWords,
} from './ticket-time-words';

const MINUTE = 60_000;

describe('timeWords', () => {
  it.each([
    [-5, '0s'],
    [40_000, '40s'],
    [12 * MINUTE + 59_000, '12m'],
    [60 * MINUTE, '1h'],
    [200 * MINUTE, '3h 20m'],
    [24 * 60 * MINUTE, '1d'],
    [(48 * 60 + 245) * MINUTE, '2d 4h'],
  ])('%i ms is %s', (ms, words) => expect(timeWords(ms)).toBe(words));
});

describe('shareWords', () => {
  it.each([
    [50, 200, '25%'],
    [1, 1000, 'under 1%'],
    [0, 1000, '0%'],
    [5, 0, '0%'],
  ])('%i of %i is %s', (ms, wall, words) => expect(shareWords(ms, wall)).toBe(words));
});

describe('timeParts', () => {
  it('leaves out what took no time, and the rest adds up to the whole', () => {
    const time = buildTime();
    const parts = timeParts(time);
    expect(parts.map((p) => p.key)).toEqual(['working', 'idle', 'queued', 'between']);
    expect(parts.reduce((sum, p) => sum + p.ms, 0)).toBe(time.wall_ms);
    expect(timeParts(buildOneRun()).map((p) => p.key)).toEqual(['working', 'idle', 'queued']);
  });
});

describe('the words of a ticket', () => {
  it('says what the whole time spans', () => {
    expect(wallWords(buildTime())).toBe('5h 30m from the first run to the end of the last');
    expect(wallWords(buildTime({ open: true }))).toBe('5h 30m from the first run until now');
    expect(wallWords(buildOneRun())).toBe('43m from the start of the run to its end');
  });

  it('names the runs of an agent only where a failed one was run again', () => {
    expect(agentTimeWords(agentTime(BUILDER, 1, 1, [80]))).toBe('Worked once, 1h 20m');
    expect(agentTimeWords(agentTime(BUILDER, 3, 2, [80]))).toBe('Worked twice in 3 runs, 1h 20m');
    expect(agentTimeWords(agentTime(BUILDER, 1, 0, [0, 0, 4]))).toBe('Has not worked yet');
  });

  it('says which runs are counted only where they are not all', () => {
    expect(countedWords(buildTime())).toBe('');
    expect(countedWords(buildTime({ others_hidden: true }))).toBe(
      'Counted from the 5 runs you may see. Hidden runs may fill some of the time between them.',
    );
    expect(countedWords(buildTime({ capped: true, runs: 200 }))).toBe(
      'Only the newest 200 runs are counted.',
    );
  });

  it('words each flag, and says nothing for a rule it does not know', () => {
    const time = buildFlagged();
    expect(time.flags.map((f) => flagWords(f, time))).toEqual([
      'Builder came back to this ticket 3 times.',
      'Reviewer came back to this ticket twice.',
      'For more than half of the time no run was open: 1d 19h of 2d.',
    ]);
    const hidden = buildFlagged({ others_hidden: true });
    expect(flagWords({ rule: 'mostly_between_runs' }, hidden)).toMatch(/no run that you may see/);
    expect(flagWords({ rule: 'later' } as never, time)).toBe('');
  });
});
