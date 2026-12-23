import { describe, expect, it } from 'vitest';
import { nextFolded } from './run-layout';

const thread = (scrollTop: number, scrollHeight = 2000) => ({
  scrollTop,
  scrollHeight,
  clientHeight: 500,
});

describe('nextFolded', () => {
  it('folds once the reader is 48px into the thread, and opens again at the top', () => {
    expect(nextFolded(false, thread(48))).toBe(false);
    expect(nextFolded(false, thread(49))).toBe(true);
    expect(nextFolded(true, thread(30))).toBe(true);
    expect(nextFolded(true, thread(0))).toBe(false);
  });

  it('leaves a thread that barely scrolls open, so folding cannot undo itself', () => {
    expect(nextFolded(false, thread(60, 580))).toBe(false);
  });
});
