// The words the Runs page uses for when and how a run went: the day it stands under, its state and
// what it took.

import type { RunRow } from '../../agents/_types';
import { formatDuration, shortElapsed } from '../../agents/_types';
import { fmtCost, fmtUsd } from '@keelgate/utils';

export interface RunDay<T> {
  /** The day as YYYY-MM-DD in the reader's time zone. */
  key: string;
  label: string;
  runs: T[];
}

const DAY_MS = 86_400_000;

/** YYYY-MM-DD in the time zone, which is how en-CA writes a date. */
const dayKey = (ms: number, timeZone: string) =>
  new Date(ms).toLocaleDateString('en-CA', { timeZone });

function dayLabel(ms: number, now: number, timeZone: string): string {
  const key = dayKey(ms, timeZone);
  if (key === dayKey(now, timeZone)) return 'Today';
  if (key === dayKey(now - DAY_MS, timeZone)) return 'Yesterday';
  const sameYear = key.slice(0, 4) === dayKey(now, timeZone).slice(0, 4);
  return new Date(ms).toLocaleDateString('en-US', {
    weekday: 'short',
    month: 'short',
    day: 'numeric',
    ...(!sameYear && { year: 'numeric' }),
    timeZone,
  });
}

/** Runs, which arrive newest first, under the day each was created. */
export function groupByDay<T extends Pick<RunRow, 'createdAt'>>(
  runs: readonly T[],
  now: number,
  timeZone: string,
): RunDay<T>[] {
  const days: RunDay<T>[] = [];
  for (const run of runs) {
    const at = Date.parse(run.createdAt);
    const key = dayKey(at, timeZone);
    const last = days.at(-1);
    if (last?.key === key) last.runs.push(run);
    else days.push({ key, label: dayLabel(at, now, timeZone), runs: [run] });
  }
  return days;
}

/** "14:32", the clock time a run was created. */
export const clockTime = (iso: string, timeZone: string) =>
  new Date(iso).toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit', timeZone });

/** "4m 12s", without the empty parts of a round time. */
const took = (ms: number) => formatDuration(ms).replace(/ 0[ms]$/, '');

/** The state in words, with how long the run has taken: "Completed in 4m 12s". */
export function stateWords(
  run: Pick<RunRow, 'state' | 'startedAt' | 'completedAt'>,
  now: number,
  /** Other agents went on with its work, so it waits for nobody. */
  handedOn = false,
): string {
  const start = run.startedAt ? Date.parse(run.startedAt) : null;
  const end = run.completedAt ? Date.parse(run.completedAt) : null;
  const time = start !== null && end !== null ? took(Math.max(0, end - start)) : null;
  const ended = (word: string, join: string) => (time === null ? word : `${word} ${join} ${time}`);
  switch (run.state) {
    case 'pending':
      return 'Queued';
    case 'starting':
      return 'Starting';
    case 'active':
      return start === null ? 'Running' : `Running for ${shortElapsed(now - start)}`;
    case 'completing':
      return 'Finishing';
    case 'idle':
      return handedOn ? 'Handed on' : 'Waiting for a reply';
    case 'completed':
      return ended('Completed', 'in');
    case 'failed':
      return ended('Failed', 'after');
    case 'budget_exhausted':
      return ended('Stopped at budget', 'after');
    case 'terminated':
      return ended('Terminated', 'after');
    default:
      return run.state;
  }
}

/** What the run used, as far as it is known: ["18 tool calls", "$0.32"]. */
export function usedWords(run: Pick<RunRow, 'toolCalls' | 'costUsd'>): string[] {
  const { toolCalls: calls, costUsd: cost } = run;
  return [
    calls ? `${calls.toLocaleString('en-US')} tool ${calls === 1 ? 'call' : 'calls'}` : '',
    cost ? (cost >= 0.01 ? fmtUsd(cost) : fmtCost(cost)) : '',
  ].filter(Boolean);
}
