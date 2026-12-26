'use client';

import { useEffect, useRef } from 'react';
import { useRead, type Read } from '@keelgate/app/(dashboard)/agents/_hooks/use-read';
import { useRunContext } from '../_context/run-context';

/**
 * Reads what the platform recorded about the run, once it has started and again each time its state
 * changes, as a run searches, proposes and gives feedback while it works.
 */
export function useRunRead<T>(url: string): Read<T> {
  const { runState } = useRunContext();
  const started = runState !== null && runState !== 'pending';
  const read = useRead<T>(started ? url : null);
  const { reload } = read;
  const last = useRef(runState);
  useEffect(() => {
    const before = last.current;
    last.current = runState;
    // The first state it starts in is read by `useRead` itself.
    if (before !== null && before !== 'pending' && before !== runState) void reload();
  }, [runState, reload]);
  return read;
}
