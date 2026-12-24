'use client';

import { useCallback, useLayoutEffect, useRef, useState, type RefObject } from 'react';

/** This close to its end the reader is at the foot of the thread. */
const FOOT = 80;

/**
 * Keeps a scrolling thread at its newest entry while the reader is at its foot, whatever is added:
 * words, a result, a notice. A reader who scrolls up or opens a row stays where they are, `away` says
 * so, and `toLatest` brings them back. `scroller` holds one child, whose height is watched. `key` names
 * what is drawn: another one starts at the foot.
 */
export function useFollow(key: unknown): {
  scroller: RefObject<HTMLDivElement | null>;
  away: boolean;
  toLatest: () => void;
} {
  const scroller = useRef<HTMLDivElement>(null);
  const following = useRef(true);
  const [away, setAway] = useState(false);

  const toLatest = useCallback(() => {
    following.current = true;
    setAway(false);
    const el = scroller.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, []);

  useLayoutEffect(() => {
    const el = scroller.current;
    const content = el?.firstElementChild;
    if (!el || !content) return;
    let last = el.scrollTop;
    const isAtFoot = () => el.scrollHeight - el.scrollTop - el.clientHeight < FOOT;
    const onScroll = () => {
      const atFoot = isAtFoot();
      // Only a move up leaves the foot: what is added under the reader also makes it further away.
      if (atFoot) following.current = true;
      else if (el.scrollTop < last) following.current = false;
      last = el.scrollTop;
      setAway(!following.current);
    };
    const follow = () => {
      if (following.current) el.scrollTop = el.scrollHeight;
      else setAway(!isAtFoot());
    };
    // Who opens a row wants to read it from its start, so what it adds does not move the page.
    const onClick = (event: MouseEvent) => {
      if (event.target instanceof Element && event.target.closest('[aria-expanded]'))
        following.current = false;
    };
    follow();
    const sizes = new ResizeObserver(follow);
    sizes.observe(content);
    el.addEventListener('scroll', onScroll, { passive: true });
    el.addEventListener('click', onClick, { capture: true });
    return () => {
      sizes.disconnect();
      el.removeEventListener('scroll', onScroll);
      el.removeEventListener('click', onClick, { capture: true });
    };
  }, [key]);

  return { scroller, away, toLatest };
}
