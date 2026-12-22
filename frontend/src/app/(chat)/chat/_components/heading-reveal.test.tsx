import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import { HeadingReveal } from './heading-reveal';

const animate = vi.fn(() => ({ cancel() {} }) as unknown as Animation);

function reducedMotion(matches: boolean) {
  vi.spyOn(window, 'matchMedia').mockImplementation(
    (query) => ({ matches, media: query }) as MediaQueryList,
  );
}

beforeEach(() => {
  animate.mockClear();
  HTMLElement.prototype.animate = animate;
});
afterEach(() => vi.restoreAllMocks());

const timings = () =>
  animate.mock.calls.map((c) => (c as unknown[])[1] as KeyframeAnimationOptions);

describe('HeadingReveal', () => {
  it('reads as one sentence with the name last', () => {
    reducedMotion(true);
    render(<HeadingReveal name="Sam" />);
    expect(
      screen.getByRole('heading', { name: 'What should we work on next, Sam?' }),
    ).toBeInTheDocument();
  });

  it('ends at "next?" without a name', () => {
    reducedMotion(true);
    render(<HeadingReveal />);
    expect(
      screen.getByRole('heading', { name: 'What should we work on next?' }),
    ).toBeInTheDocument();
  });

  it('plays the seven words in within 600 ms', () => {
    reducedMotion(false);
    render(<HeadingReveal name="Sam" />);
    const words = timings();
    expect(words).toHaveLength(7);
    expect(words.every((t) => t.duration === 280)).toBe(true);
    expect(Math.max(...words.map((t) => t.delay as number)) + 280).toBe(600);
  });

  it('shows the words in place under reduced motion', () => {
    reducedMotion(true);
    render(<HeadingReveal name="Sam" />);
    expect(animate).not.toHaveBeenCalled();
  });
});
