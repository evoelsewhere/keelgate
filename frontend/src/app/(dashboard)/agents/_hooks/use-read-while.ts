'use client';

import { useEffect } from 'react';
import { useRead, type Read } from './use-read';

/** Reads `url`, and again every `everyMs` while `changing` says that the answer is not final. */
export function useReadWhile<T>(
  url: string | null,
  changing: (data: T) => boolean,
  everyMs = 5_000,
): Read<T> {
  const read = useRead<T>(url);
  const { data, reload } = read;
  const again = data !== null && changing(data);
  useEffect(() => {
    if (!again) return;
    const timer = setInterval(() => void reload(), everyMs);
    return () => clearInterval(timer);
  }, [again, everyMs, reload]);
  return read;
}
