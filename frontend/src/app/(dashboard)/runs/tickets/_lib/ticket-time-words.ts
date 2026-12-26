// The words an open ticket uses for where its time went.

import type { TicketAgentTime, TicketFlag, TicketTime } from '@keelgate/shared/api';

/** "40s", "12m", "3h 20m", "2d 4h": the two largest units, without one that is zero. */
export function timeWords(ms: number): string {
  const s = Math.max(0, Math.floor(ms / 1000));
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m`;
  const h = Math.floor(m / 60);
  const [large, small] =
    h < 24
      ? [`${h}h`, m % 60 ? `${m % 60}m` : '']
      : [`${Math.floor(h / 24)}d`, h % 24 ? `${h % 24}h` : ''];
  return small ? `${large} ${small}` : large;
}

export interface TimePart {
  key: string;
  label: string;
  ms: number;
  color: string;
}

/** The parts of the bar in its order, without those that took no time. The time without a run has the faintest colour. */
export function timeParts(t: TicketTime): TimePart[] {
  return [
    { key: 'working', label: 'Working', ms: t.working_ms, color: 'var(--block-viz-1)' },
    {
      key: 'idle',
      label: 'Open without work',
      ms: t.open_idle_ms,
      color: 'var(--block-viz-4)',
    },
    {
      key: 'queued',
      label: 'Queued or starting',
      ms: t.queued_ms + t.starting_ms,
      color: 'var(--block-viz-2)',
    },
    { key: 'unknown', label: 'Not known', ms: t.unknown_ms, color: 'var(--block-viz-3)' },
    {
      key: 'between',
      label: 'Between runs',
      ms: t.between_runs_ms,
      color: 'var(--block-viz-rest)',
    },
  ].filter((p) => p.ms > 0);
}

/** A part's share of the whole: "42%", and "under 1%" for one that would read as nothing. */
export function shareWords(ms: number, wall: number): string {
  const percent = wall > 0 ? (ms / wall) * 100 : 0;
  return percent > 0 && percent < 1 ? 'under 1%' : `${Math.round(percent)}%`;
}

/** "3h 20m from the first run until now". */
export function wallWords(t: TicketTime): string {
  const end = t.open ? 'until now' : 'to the end of the last';
  return t.runs === 1
    ? `${timeWords(t.wall_ms)} from the start of the run ${t.open ? end : 'to its end'}`
    : `${timeWords(t.wall_ms)} from the first run ${end}`;
}

/** Which runs the figures count, for a ticket where they are not all. Empty where they are. */
export function countedWords(t: TicketTime): string {
  const runs = t.runs === 1 ? 'run' : 'runs';
  return [
    t.capped ? `Only the newest ${t.runs} runs are counted.` : '',
    t.others_hidden
      ? `Counted from the ${t.capped || t.runs === 1 ? '' : `${t.runs} `}${runs} you may see. Hidden runs may fill some of the time between them.`
      : '',
  ]
    .filter(Boolean)
    .join(' ');
}

const times = (n: number) => (n === 1 ? 'once' : n === 2 ? 'twice' : `${n} times`);

/** "Worked 3 times in 4 runs, 1h 20m". The runs are named only where a failed one was run again. */
export function agentTimeWords(a: TicketAgentTime): string {
  if (a.times_worked === 0) return 'Has not worked yet';
  const runs = a.runs > a.times_worked ? ` in ${a.runs} runs` : '';
  const worked = a.working_ms > 0 ? `, ${timeWords(a.working_ms)}` : '';
  return `Worked ${times(a.times_worked)}${runs}${worked}`;
}

/** A flag in plain words. Empty for a rule this console does not know. */
export function flagWords(flag: TicketFlag, t: TicketTime): string {
  switch (flag.rule) {
    case 'agent_came_back':
      return `${flag.agent.name} came back to this ticket ${times(flag.times_worked - 1)}.`;
    case 'mostly_between_runs':
      return `For more than half of the time no run ${t.others_hidden ? 'that you may see ' : ''}was open: ${timeWords(t.between_runs_ms)} of ${timeWords(t.wall_ms)}.`;
    default:
      return '';
  }
}
