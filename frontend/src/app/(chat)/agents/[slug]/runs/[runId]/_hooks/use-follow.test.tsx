import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { Button, Stack } from '@keelgate/hades';
import { useFollow } from './use-follow';

let grew: () => void = () => {};
beforeEach(() => {
  vi.stubGlobal(
    'ResizeObserver',
    class {
      constructor(callback: () => void) {
        grew = callback;
      }
      observe() {}
      disconnect() {}
    },
  );
});
afterEach(() => vi.unstubAllGlobals());

function Thread({ tab = 'activity', follows = true }: { tab?: string; follows?: boolean }) {
  const { scroller, away, toLatest } = useFollow(tab, follows);
  return (
    <>
      <Stack ref={scroller} data-slot="scroller">
        <Stack>
          <Button aria-expanded={false}>Open</Button>
          <Stack data-composer>
            <Button aria-expanded={false}>Add</Button>
          </Stack>
        </Stack>
      </Stack>
      {away && <Button onClick={toLatest}>Latest</Button>}
    </>
  );
}

/** A window of 100 px on a thread whose height the test sets; jsdom has no layout. */
function mount() {
  const { rerender } = render(<Thread />);
  const el = document.querySelector<HTMLElement>('[data-slot=scroller]')!;
  let height = 500;
  Object.defineProperty(el, 'clientHeight', { value: 100 });
  Object.defineProperty(el, 'scrollHeight', { get: () => height });
  const grow = (to: number) => {
    height = to;
    act(() => grew());
  };
  const scrollTo = (top: number) => {
    el.scrollTop = top;
    fireEvent.scroll(el);
  };
  grow(500);
  scrollTo(400);
  return { el, grow, scrollTo, rerender };
}
const latest = () => screen.queryByRole('button', { name: 'Latest' });

describe('useFollow', () => {
  it('stays at the foot whatever is added', () => {
    const { el, grow } = mount();
    grow(900);
    expect(el.scrollTop).toBe(900);
    expect(latest()).toBeNull();
  });

  it('leaves a reader who scrolled up where they are, and brings them back when asked', () => {
    const { el, grow, scrollTo } = mount();
    scrollTo(200);
    grow(900);
    expect(el.scrollTop).toBe(200);
    fireEvent.click(latest()!);
    expect(el.scrollTop).toBe(900);
    expect(latest()).toBeNull();
    grow(1200);
    expect(el.scrollTop).toBe(1200);
  });

  it('follows again once the reader is back at the foot', () => {
    const { el, grow, scrollTo } = mount();
    scrollTo(200);
    scrollTo(390);
    expect(latest()).toBeNull();
    grow(900);
    expect(el.scrollTop).toBe(900);
  });

  it('does not move when the reader opens a row', () => {
    const { el, grow } = mount();
    fireEvent.click(screen.getByRole('button', { name: 'Open' }));
    grow(900);
    expect(el.scrollTop).toBe(400);
    expect(latest()).not.toBeNull();
  });

  it('goes on following when a menu of the composer opens', () => {
    const { el, grow } = mount();
    fireEvent.click(screen.getByRole('button', { name: 'Add' }));
    grow(900);
    expect(el.scrollTop).toBe(900);
  });

  it('starts another view at its top when there is nothing to follow in it', () => {
    const { el, grow, rerender } = mount();
    rerender(<Thread tab="result" follows={false} />);
    expect(el.scrollTop).toBe(0);
    grow(900);
    expect(el.scrollTop).toBe(0);
    rerender(<Thread />);
    expect(el.scrollTop).toBe(900);
  });

  it('leaves the reader in place when what they follow is over', () => {
    const { el, scrollTo, rerender } = mount();
    scrollTo(200);
    rerender(<Thread follows={false} />);
    expect(el.scrollTop).toBe(200);
  });
});
