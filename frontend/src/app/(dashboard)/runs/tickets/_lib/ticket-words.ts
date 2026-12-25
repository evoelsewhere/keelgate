// The words the page of tickets uses for where a ticket is, its stage and what is known of it.

import { PROVIDER_NAME } from '@keelgate/components';
import type { RunSource, Ticket, TicketObject, TicketStage } from '@keelgate/shared/api';
import { shortElapsed, shortRelativeTime } from '../../../agents/_types';

/** The groups of the page in their order, with the heading of each. */
export const GROUPS: { group: Ticket['group']; label: string }[] = [
  { group: 'waiting', label: 'Waiting for a person' },
  { group: 'working', label: 'At work or queued' },
  { group: 'resting', label: 'Nothing running' },
];

/** "4m ago", or "just now". */
export function ago(iso: string, now: number): string {
  const short = shortRelativeTime(iso, now);
  return short === 'now' ? 'just now' : `${short} ago`;
}

/** The ticket's name: its title, else the reference of its first issue or pull request. */
export const ticketTitle = (t: Ticket): string => t.title || t.objects[0]?.label || 'Ticket';

/** Who is at work, or whom the ticket waits for, and for how long: "Builder at work for 12m". */
export function whereWords({ run }: Pick<Ticket, 'run'>, now: number): string {
  const { name } = run.agent;
  const since = `for ${shortElapsed(now - Date.parse(run.since))}`;
  switch (run.state) {
    case 'idle':
      return `${name} waits for a reply ${since}`;
    case 'pending':
      return `${name} queued ${since}`;
    case 'starting':
      return `${name} is starting`;
    case 'active':
      return `${name} at work ${since}`;
    case 'completing':
      return `${name} is finishing`;
    case 'failed':
      return `${name} failed ${ago(run.since, now)}`;
    case 'budget_exhausted':
      return `${name} stopped at its budget ${ago(run.since, now)}`;
    default:
      return `${name} finished ${ago(run.since, now)}`;
  }
}

/** The stage with since when, as far as that is known: "build, 2h". */
export const stageWords = (s: TicketStage, now: number): string =>
  s.since ? `${s.name}, ${shortElapsed(now - Date.parse(s.since))}` : s.name;

/** What an open ticket says of one object's stage, and when its provider was last heard. */
export function objectWords(o: TicketObject, stages: boolean, now: number): string {
  const provider = PROVIDER_NAME[o.provider as NonNullable<RunSource['provider']>] ?? o.provider;
  const heard = o.heard_at
    ? `${provider} last sent something about it ${ago(o.heard_at, now)}.`
    : '';
  if (!stages) return heard;
  let stage: string;
  if (o.stage) {
    stage = `Stage ${o.stage.name}${o.stage.since ? `, set ${ago(o.stage.since, now)}` : ''}.`;
  } else if (!o.stage_unknown) stage = 'No stage.';
  else if (o.provider !== 'github') stage = 'Stage not known: stages are read from GitHub only.';
  else if (o.heard_at) stage = 'Stage not known since its trigger source was turned off.';
  else stage = 'Stage not known until its next event.';
  return [stage, heard].filter(Boolean).join(' ');
}

/** "3 runs", and that there are others the viewer may not see. */
export const runsWords = (t: Pick<Ticket, 'runs' | 'others_hidden'>): string =>
  `${t.runs} ${t.runs === 1 ? 'run' : 'runs'}${t.others_hidden ? ', others are hidden' : ''}`;
