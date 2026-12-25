import { describe, expect, it } from 'vitest';
import {
  RESULT_OPTIONS,
  chosenResults,
  clockTime,
  dayUnlessToday,
  durationWords,
  resultFilter,
  resultWords,
  shortDay,
  tokenSplit,
} from './log-words';

describe('resultWords', () => {
  it.each([
    ['success', 'Succeeded'],
    ['provider_error', 'Provider error'],
    ['policy_denied', 'Denied by policy'],
    ['model_not_found', 'Model not found'],
    ['budget_exceeded', 'Limit reached'],
    ['auth_error', 'Not signed in'],
    ['timeout', 'Timed out'],
    ['routing_failed', 'No route'],
    ['canceled', 'Canceled'],
  ] as const)('reads %s as %s', (status, words) => {
    expect(resultWords(status)).toBe(words);
  });
});

describe('the status filter', () => {
  const failures = RESULT_OPTIONS.map((o) => o.value).filter((v) => v !== 'success');

  it('writes every failure as failed, and none and all as no filter', () => {
    expect(resultFilter(new Set(failures))).toBe('failed');
    expect(resultFilter(new Set())).toBe('');
    expect(resultFilter(new Set([...failures, 'success']))).toBe('');
    expect(resultFilter(new Set(['timeout', 'success']))).toBe('success,timeout');
  });

  it('reads what it writes and leaves out what it does not know', () => {
    expect([...chosenResults('failed')]).toEqual(failures);
    expect([...chosenResults('timeout,nonsense,constructor')]).toEqual(['timeout']);
    expect(chosenResults('').size).toBe(0);
  });
});

describe('durationWords', () => {
  it('counts in milliseconds under a second and in seconds from there', () => {
    expect(durationWords(0)).toBe('0ms');
    expect(durationWords(640)).toBe('640ms');
    expect(durationWords(2140)).toBe('2.1s');
    expect(durationWords(61_000)).toBe('61.0s');
  });
});

describe('time of a request', () => {
  it('writes the 24-hour clock and the day in the reader’s time zone', () => {
    expect(clockTime('2026-12-23T00:54:47Z', 'UTC')).toBe('00:54:47');
    expect(clockTime('2026-12-22T23:54:47Z', 'Asia/Tokyo')).toBe('08:54:47');
    expect(shortDay('2026-12-22T23:54:47Z', 'Asia/Tokyo')).toBe('Dec 23');
  });
});

describe('tokenSplit', () => {
  it('names input and output, and the cache only when it was used', () => {
    const none = { cache_read_input_tokens: 0, cache_creation_input_tokens: 0 };
    expect(tokenSplit({ prompt_tokens: 18_000, completion_tokens: 1320, ...none })).toBe(
      '18,000 input, 1,320 output',
    );
    expect(
      tokenSplit({
        prompt_tokens: 10,
        completion_tokens: 2,
        cache_read_input_tokens: 4000,
        cache_creation_input_tokens: 7,
      }),
    ).toBe('10 input, 2 output, 4,000 cache read, 7 cache write');
  });
});

describe('dayUnlessToday', () => {
  const now = Date.parse('2026-12-24T18:00:00Z');

  it('is silent about today and names any other day, in the reader’s time zone', () => {
    expect(dayUnlessToday('2026-12-24T00:30:00Z', now, 'UTC')).toBeNull();
    expect(dayUnlessToday('2026-12-22T00:17:44Z', now, 'UTC')).toBe('Dec 22');
    // 18:00 UTC is the 25th in Ho Chi Minh City, so a request at 10:00 UTC was yesterday there.
    expect(dayUnlessToday('2026-12-24T10:00:00Z', now, 'Asia/Ho_Chi_Minh')).toBe('Dec 24');
  });

  it('names the year of the same day in another one', () => {
    expect(dayUnlessToday('2025-12-24T10:00:00Z', now, 'UTC')).toBe('Dec 24, 2025');
  });
});
