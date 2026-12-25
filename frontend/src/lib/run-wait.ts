// The words for what a queued run waits for, the same on the page of the run and in the list of runs.

import { pauseEnd } from '@keelgate/lib/run-pause';
import type { QueuedRun } from '@keelgate/shared/api';

const GIB = 2 ** 30;
const ORDINALS = ['', 'First', 'Second', 'Third', 'Fourth', 'Fifth'];

/** Host memory for people: "512 MB", "5.6 GB". */
function memory(bytes: number): string {
  if (bytes < GIB) return `${Math.round(bytes / 2 ** 20)} MB`;
  return `${Math.round((bytes / GIB) * 10) / 10} GB`;
}

/** How many agents are named before the rest are counted. */
const NAMED = 2;

/** Who holds the memory that is not free, as far as the reader may know it. */
function holders(wait: QueuedRun): string {
  const names = (wait.held_by ?? []).map((a) => a.name);
  const more = names.length - NAMED;
  const parts = names.slice(0, NAMED);
  if (more > 0) parts.push(`${more} more ${more === 1 ? 'agent' : 'agents'}`);
  if (wait.held_by_others) parts.push('other work on this host');
  if (parts.length === 0) return '';
  const last = parts.pop();
  const who = parts.length > 0 ? `${parts.join(', ')} and ${last}` : `${last}`;
  const one = parts.length === 0;
  return `${who.charAt(0).toUpperCase()}${who.slice(1)} ${one ? 'holds' : 'hold'} the rest.`;
}

function place(wait: QueuedRun): string {
  if (!wait.place) return '';
  const word = ORDINALS[wait.place] ?? `Number ${wait.place}`;
  return `${word} in line${wait.others_ahead ? ', after other work on this host' : ''}.`;
}

function reason(wait: QueuedRun, clock: (iso: string) => string): string {
  const agent = wait.agent.name;
  switch (wait.reason) {
    case 'memory': {
      if (!wait.needed_bytes) return 'Waiting for memory.';
      const free = memory(wait.free_bytes ?? 0);
      return `Waiting for memory: needs ${memory(wait.needed_bytes)}, ${free} ${free === '1 GB' ? 'is' : 'are'} free.`;
    }
    case 'agent_limit': {
      const [running, limit] = [wait.running ?? 0, wait.limit ?? 0];
      return running < limit
        ? `Waiting for ${agent}: an earlier run of it goes first.`
        : `Waiting for ${agent}: ${running} of ${limit} ${limit === 1 ? 'run is' : 'runs are'} at work.`;
    }
    case 'agent_full':
      return `Waiting for room at ${agent}: its containers are full.`;
    case 'container':
      return `Waiting for a container for ${agent} to start.`;
    case 'agent_setup':
      return `Waiting for ${agent}, which is still being set up.`;
    case 'retry': {
      const n = wait.failures ?? 1;
      const failed = `The start failed ${n === 1 ? 'once' : `${n} times`}.`;
      return wait.retry_at ? `${failed} The next try is at ${clock(wait.retry_at)}.` : failed;
    }
    case 'paused': {
      const until = wait.pause_ends_at ? ` at ${pauseEnd(wait.pause_ends_at)}` : '';
      const why = wait.pause_reason ? `: ${wait.pause_reason.replace(/\.$/, '')}` : '';
      return `Waiting for the pause to end${until}${why}.`;
    }
    case 'turn':
      return 'Waiting for its turn.';
    default:
      // A reason of a newer service.
      return 'Waiting in the queue.';
  }
}

/** What a queued run waits for, in a few sentences. `clock` writes a time in the reader's zone. */
export function waitWords(wait: QueuedRun, clock: (iso: string) => string): string {
  const held = wait.reason === 'memory' ? holders(wait) : '';
  // The line is kept among runs of one size, so the reader is told how a later run can start first.
  const pass = wait.reason === 'memory' && wait.place ? 'A smaller run may start first.' : '';
  return [reason(wait, clock), held, place(wait), pass].filter(Boolean).join(' ');
}
