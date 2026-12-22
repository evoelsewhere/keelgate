import { describe, expect, it } from 'vitest';
import { clockTime, durationWords, resultWords, shortDay, tokenSplit } from './log-words';

describe('resultWords', () => {
  it.each([
    ['success', 'Succeeded'],
    ['provider_error', 'Provider error'],
    ['policy_denied', 'Denied by policy'],
    ['auth_error', 'Not signed in'],
    ['timeout', 'Timed out'],
    ['routing_failed', 'No route'],
    ['canceled', 'Canceled'],
  ] as const)('reads %s as %s', (status, words) => {
    expect(resultWords(status)).toBe(words);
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
