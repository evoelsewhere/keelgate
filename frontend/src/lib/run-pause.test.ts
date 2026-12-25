import { describe, expect, it } from 'vitest';
import { atWorkWords, pauseEnd } from './run-pause';

describe('pauseEnd', () => {
  const now = Date.parse('2026-12-25T14:30:00Z');
  it('names the day only when it is another one for the reader', () => {
    expect(pauseEnd('2026-12-25T16:30:00Z', now, 'UTC')).toBe('16:30');
    expect(pauseEnd('2026-12-26T09:00:00Z', now, 'UTC')).toBe('Sat 09:00');
    // The same moment is past midnight in Tokyo.
    expect(pauseEnd('2026-12-25T16:30:00Z', now, 'Asia/Tokyo')).toBe('Sat 01:30');
  });
});

describe('atWorkWords', () => {
  it.each([
    [0, 'No run is at work any more.'],
    [1, '1 run is still at work.'],
    [2, '2 runs are still at work.'],
  ])('%i', (n, words) => expect(atWorkWords(n)).toBe(words));
});
