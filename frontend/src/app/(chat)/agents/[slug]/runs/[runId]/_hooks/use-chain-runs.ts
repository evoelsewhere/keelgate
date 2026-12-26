'use client';

import { useEffect, useState } from 'react';
import { fetchRead } from '@keelgate/app/(dashboard)/agents/_services/agents-api';
import { ApiRoute } from '@keelgate/lib/routing';
import type { RunLinkChainResponse } from '@keelgate/shared/api';
import {
  chainRunsOf,
  chainTotalOf,
  handedOnTo,
  type ChainRun,
  type ChainTotal,
} from '../_lib/chain-runs';

/** The open run's link chain: its runs, the label of what linked them, and a read error. */
export interface ChainRuns {
  runs: ChainRun[];
  /** Those that went on with the open run's work. */
  handedTo: ChainRun[];
  linkedBy: string | null;
  /** What the chain cost, null for a run on its own. */
  total: ChainTotal | null;
  error: string | null;
}

const NONE: ChainRuns = { runs: [], handedTo: [], linkedBy: null, total: null, error: null };

/** How often the chain is read again, since the next agent starts after this run did its work. */
const POLL_MS = 15_000;

/**
 * The runs of the run's link chain, read again while the page shows. A run in no chain reads nothing
 * and returns none, unless a trigger started it: the next agent may put it into a chain.
 */
export function useChainRuns(
  runId: string,
  chainId: string | undefined,
  byTrigger = false,
): ChainRuns {
  const follow = Boolean(chainId) || byTrigger;
  const [read, setRead] = useState<{ runId: string; chain: ChainRuns } | null>(null);
  useEffect(() => {
    if (!follow) return;
    let current = true;
    const load = () =>
      void fetchRead<RunLinkChainResponse>(ApiRoute.runs.chain(runId)).then(({ data }) => {
        if (!current) return;
        setRead((known) => {
          if (data) {
            const runs = chainRunsOf(data.runs, runId);
            return {
              runId,
              chain: {
                runs,
                handedTo: handedOnTo(data.runs, runId),
                linkedBy: data.linked_by,
                total: chainTotalOf(data.total, runs),
                error: null,
              },
            };
          }
          // What was read stays when a later read fails.
          return known?.runId === runId && known.chain.runs.length > 0
            ? known
            : { runId, chain: { ...NONE, error: 'The chain’s runs could not be loaded.' } };
        });
      });
    load();
    const timer = setInterval(() => {
      if (document.visibilityState === 'visible') load();
    }, POLL_MS);
    return () => {
      current = false;
      clearInterval(timer);
    };
  }, [runId, chainId, follow]);
  return follow && read?.runId === runId ? read.chain : NONE;
}
