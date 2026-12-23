'use client';

import { useCallback, useEffect, useState } from 'react';
import { sectionId } from './parts';

/** Which section is being read, and a jump to another. */
export function useSectionSpy(ids: string[]) {
  const [current, setCurrent] = useState(ids[0] ?? '');
  const key = ids.join(' ');

  useEffect(() => {
    if (typeof IntersectionObserver === 'undefined') return;
    const visible = new Set<string>();
    const order = key.split(' ');
    const observer = new IntersectionObserver(
      (entries) => {
        for (const entry of entries) {
          if (entry.isIntersecting) visible.add(entry.target.id);
          else visible.delete(entry.target.id);
        }
        const first = order.find((id) => visible.has(sectionId(id)));
        if (first) setCurrent(first);
      },
      // The upper part of the window is what is being read.
      { rootMargin: '0px 0px -60% 0px' },
    );
    for (const id of order) {
      const element = document.getElementById(sectionId(id));
      if (element) observer.observe(element);
    }
    return () => observer.disconnect();
  }, [key]);

  const jump = useCallback((id: string) => {
    setCurrent(id);
    document.getElementById(sectionId(id))?.scrollIntoView?.({ block: 'start' });
  }, []);

  return { current, jump };
}
