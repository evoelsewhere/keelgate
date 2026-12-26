'use client';

import { useCallback, useEffect, useRef, useState } from 'react';
import { fetchRead } from '../_services/agents-api';

export interface Read<T> {
  /** Null while the first answer is awaited and after a failed one. A later failure keeps it. */
  data: T | null;
  error: string | null;
  loading: boolean;
  /** Reads again and keeps what is shown until the answer is there. Resolves to that answer. */
  reload: () => Promise<T | null>;
  /** Reads again from nothing, for a retry after an error. */
  retry: () => void;
}

interface Answer<T> {
  url: string;
  data: T | null;
  error: string | null;
}

/** Reads a BFF route, and again when `url` changes. A null `url` reads nothing. */
export function useRead<T>(url: string | null): Read<T> {
  const [answer, setAnswer] = useState<Answer<T> | null>(null);
  // Only the newest request lands, and none for a `url` that is no longer read.
  const latest = useRef<symbol | null>(null);

  /** Reads `from` and puts the answer in place, unless a newer request or an unmount overtook it. */
  const read = useCallback((from: string): Promise<T | null> => {
    const mine = Symbol();
    latest.current = mine;
    return fetchRead<T>(from).then(({ data, error }) => {
      if (latest.current === mine)
        setAnswer((prev) => ({
          url: from,
          data: data ?? (prev?.url === from ? prev.data : null),
          error,
        }));
      return data;
    });
  }, []);

  useEffect(() => {
    if (url !== null) void read(url);
    return () => {
      latest.current = null;
    };
  }, [url, read]);

  const reload = useCallback(() => (url === null ? Promise.resolve(null) : read(url)), [url, read]);

  const retry = useCallback(() => {
    setAnswer(null);
    void reload();
  }, [reload]);

  const current = answer?.url === url ? answer : null;
  return {
    data: current?.data ?? null,
    error: current?.error ?? null,
    loading: url !== null && current === null,
    reload,
    retry,
  };
}
