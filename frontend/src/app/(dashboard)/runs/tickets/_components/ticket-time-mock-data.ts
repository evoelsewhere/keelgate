// Example data for the stories and tests of where a ticket's time went.

import type { RunAgentRef, TicketAgentTime, TicketTime, TimeParts } from '@keelgate/shared/api';

const MINUTE = 60_000;

/** Times in minutes: working, open without work, queued, starting and not known. */
type Minutes = [
  working: number,
  idle?: number,
  queued?: number,
  starting?: number,
  unknown?: number,
];

const parts = ([working, idle = 0, queued = 0, starting = 0, unknown = 0]: Minutes): TimeParts => ({
  working_ms: working * MINUTE,
  open_idle_ms: idle * MINUTE,
  queued_ms: queued * MINUTE,
  starting_ms: starting * MINUTE,
  unknown_ms: unknown * MINUTE,
});

const ref = (slug: string, name: string): RunAgentRef => ({ id: `at-${slug}`, slug, name });
export const SCOPER = ref('scoper', 'Scoper');
export const BUILDER = ref('builder', 'Builder');
export const REVIEWER = ref('reviewer', 'Reviewer');

export const agentTime = (
  agent: RunAgentRef,
  runs: number,
  times_worked: number,
  minutes: Minutes,
): TicketAgentTime => ({ agent, runs, times_worked, ...parts(minutes) });

/** A ticket's time whose wall time is the sum of its parts. */
export function timeOf(
  minutes: Minutes,
  between: number,
  agents: TicketAgentTime[],
  more: Partial<TicketTime> = {},
): TicketTime {
  const wall = minutes.reduce<number>((sum, n) => sum + (n ?? 0), between) * MINUTE;
  const to = Date.now() - 5 * MINUTE;
  return {
    ticket_id: 'retry',
    from: new Date(to - wall).toISOString(),
    to: new Date(to).toISOString(),
    open: false,
    runs: agents.reduce((sum, a) => sum + a.runs, 0),
    others_hidden: false,
    capped: false,
    wall_ms: wall,
    between_runs_ms: between * MINUTE,
    ...parts(minutes),
    agents,
    flags: [],
    ...more,
  };
}

/** Three agents, one of which ran a failed run again: 5h 30m in all. */
export const buildTime = (more: Partial<TicketTime> = {}): TicketTime =>
  timeOf(
    [150, 95, 6, 4],
    75,
    [
      agentTime(SCOPER, 1, 1, [20, 5, 1, 1]),
      agentTime(BUILDER, 3, 2, [105, 80, 4, 2]),
      agentTime(REVIEWER, 1, 1, [25, 10, 1, 1]),
    ],
    more,
  );

/** One run, no time between runs. */
export const buildOneRun = (): TicketTime =>
  timeOf([12, 30, 0, 1], 0, [agentTime(SCOPER, 1, 1, [12, 30, 0, 1])]);

/** Both rules apply: an agent came back three times, and most of two days had no run. */
export const buildFlagged = (more: Partial<TicketTime> = {}): TicketTime =>
  timeOf(
    [200, 60, 15, 5],
    2600,
    [agentTime(BUILDER, 4, 4, [150, 40, 10, 3]), agentTime(REVIEWER, 3, 3, [50, 20, 5, 2])],
    {
      flags: [
        { rule: 'agent_came_back', agent: BUILDER, times_worked: 4 },
        { rule: 'agent_came_back', agent: REVIEWER, times_worked: 3 },
        { rule: 'mostly_between_runs' },
      ],
      ...more,
    },
  );
