'use client';

import { useMemo } from 'react';
import { fetchMentionables, tagOfAddress, toGroups } from './tags';

/** The search a message field of one agent, and of one run once it has started, tags from. */
export function useTagSearch(agentTypeId: string | undefined, runId?: string) {
  return useMemo(
    () =>
      agentTypeId
        ? {
            onSearch: async (q: string, signal: AbortSignal) =>
              toGroups(await fetchMentionables(agentTypeId, { q, run: runId }, signal)),
            onPasteText: (text: string, signal: AbortSignal) =>
              tagOfAddress(agentTypeId, text, signal),
          }
        : null,
    [agentTypeId, runId],
  );
}
