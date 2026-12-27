// The words for how a factory is doing and where its tickets are. They say what the runs show and no more: whether a
// check passed or a pull request was merged is not known.

import {
  GENERAL_FACTORY,
  type AgentIdentityMode,
  type Factory,
  type FactoryActivity,
  type FactoryMember,
  type FactoryRight,
  type FactoryRole,
  type FactoryTicket,
} from '@keelgate/shared/api';
import { shortElapsed } from '../../agents/_types';
import type { TriggerRow } from '../../triggers/_types';
import type { FlowModel } from './flow-model';
import { importState, refusedItems } from './repository-import';

export interface StateWords {
  text: string;
  tone: 'healthy' | 'degraded' | 'error' | 'pending' | 'idle';
}

/** The ids of the agents or the triggers of a factory. */
export const memberIds = (members: readonly FactoryMember[]): ReadonlySet<string> =>
  new Set(members.map((m) => m.id));

/** Whether the caller may do something there. */
export const mayIn = (factory: Pick<Factory, 'rights'>, right: FactoryRight): boolean =>
  factory.rights?.includes(right) ?? false;

/** Whether the caller may write agents of the mode, or of any, in the factory. */
export const mayWriteAgents = (factory: Pick<Factory, 'rights'>, mode?: AgentIdentityMode) =>
  (mode !== 'autonomous' && mayIn(factory, 'agents:delegated:write')) ||
  (mode !== 'delegated' && mayIn(factory, 'agents:autonomous:write'));

/** Whether the caller can put an agent into the factory here. One of a repository takes its agents from there. */
export const takesAgents = (factory: Factory, mode?: AgentIdentityMode): boolean =>
  !factory.import && mayWriteAgents(factory, mode);

/**
 * Where a new agent goes: the wanted factory when it takes agents of the caller, else General, else the first that does.
 * General need not be in the list, which leaves it out while it is empty.
 */
export function placeForAgents(
  factories: readonly Factory[],
  wanted: string,
  mayGeneral: boolean,
): string {
  if (wanted !== GENERAL_FACTORY && factories.some((f) => f.id === wanted && takesAgents(f)))
    return wanted;
  if (mayGeneral) return GENERAL_FACTORY;
  return factories.find((f) => !f.general && takesAgents(f))?.id ?? GENERAL_FACTORY;
}

/** The triggers of the factory that the viewer may see. */
export function factoryTriggers(factory: Factory, triggers: TriggerRow[] | null): TriggerRow[] {
  const ids = memberIds(factory.triggers);
  return triggers?.filter((t) => ids.has(t.id)) ?? [];
}

/** What a person can be in a factory, from the least to the most. */
export const ROLE_WORDS: Record<FactoryRole, { title: string; says: string }> = {
  viewer: {
    title: 'Viewer',
    says: 'Sees its agents, triggers, deliveries, runs and costs.',
  },
  runner: {
    title: 'Runner',
    says: 'Also starts and messages its agents, and fires its manual triggers.',
  },
  builder: {
    title: 'Builder',
    says: 'Also turns its triggers on and off, and writes its delegated agents.',
  },
  manager: {
    title: 'Manager',
    says: 'Does everything, its triggers, autonomous agents, settings and people included.',
  },
};

export const FACTORY_ROLES = Object.keys(ROLE_WORDS) as FactoryRole[];

export const isFactoryRole = (value: string): value is FactoryRole => value in ROLE_WORDS;

/** Whether nothing starts the factory by itself. */
export const isOff = (triggers: TriggerRow[]) =>
  triggers.length > 0 && triggers.every((t) => !t.enabled);

/** The state of a factory, the most urgent first. */
export function factoryState(factory: Factory, triggers: TriggerRow[]): StateWords {
  const { import: repository } = factory;
  const settled: StateWords = isOff(triggers)
    ? { text: 'Turned off', tone: 'idle' }
    : { text: repository ? 'In step' : 'Ready', tone: 'healthy' };
  if (!repository) return factory.agents.length > 0 ? settled : { text: 'Empty', tone: 'idle' };
  switch (importState(repository)) {
    case 'error':
      return { text: 'Not synced', tone: 'error' };
    case 'refused': {
      const n = refusedItems(repository).length;
      return { text: `${n} of ${repository.items.length} not applied`, tone: 'degraded' };
    }
    case 'working':
      return { text: 'Applying the changes', tone: 'pending' };
    case 'synced':
      return settled;
  }
}

export const inWork = (activity: FactoryActivity) =>
  activity.tickets.filter((t) => t.group !== 'resting').length;

export const waitsForReply = (activity: FactoryActivity) =>
  activity.tickets.filter((t) => t.group === 'waiting').length;

/** Whether an agent works on it now. One that waits for a reply or in the queue stands still. */
export const isMoving = (ticket: Pick<FactoryTicket, 'group' | 'run'>) =>
  ticket.group === 'working' && ticket.run.state !== 'pending';

/** "50+" where the list was cut. */
export const orMore = (n: number, capped: boolean) => (capped ? `${n}+` : String(n));

/** "#168" of "acme/api#168", as short as a badge needs it. A longer name is cut in the badge only. */
export function ticketRef(ticket: Pick<FactoryTicket, 'objects'>): string | null {
  const label = ticket.objects[0]?.label;
  if (!label) return null;
  const at = label.lastIndexOf('#');
  return at >= 0 ? label.slice(at) : label;
}

/** "PR #168", "#171", or the title when the ticket is no issue. */
export function ticketName(ticket: Pick<FactoryTicket, 'objects' | 'title'>): string {
  const ref = ticketRef(ticket);
  if (!ref) return ticket.title || 'Ticket';
  return ticket.objects[0]!.kind === 'pull_request' ? `PR ${ref}` : ref;
}

export interface PlaceWords {
  text: string;
  /** How long it is there, or how long ago the last run ended. */
  since: string;
  /** It waits for an answer. */
  waits: boolean;
}

/** Where a ticket is: "Build check" for 22m, "Build waits for a reply", or "Last at Review" that ended 1h ago. */
export function placeWords(ticket: FactoryTicket, model: FlowModel, now: number): PlaceWords {
  const { run } = ticket;
  const step = model.nodes.find((n) => n.id === ticket.step)?.title;
  // Without a step the agent is what is known.
  const place = step ?? run.agent.name;
  const passed = shortElapsed(now - Date.parse(run.since));
  const ago = `${passed} ago`;
  switch (run.state) {
    case 'idle':
      return ticket.group === 'waiting'
        ? { text: `${place} waits for a reply`, since: passed, waits: true }
        : { text: `Last at ${place}, still open`, since: passed, waits: false };
    case 'pending':
      return { text: `Queued for ${place}`, since: passed, waits: false };
    case 'starting':
    case 'active':
    case 'completing':
      return { text: place, since: passed, waits: false };
    case 'failed':
      return { text: `Last at ${place}, failed`, since: ago, waits: false };
    case 'budget_exhausted':
      return { text: `Last at ${place}, out of budget`, since: ago, waits: false };
    default:
      return { text: `Last at ${place}, ended`, since: ago, waits: false };
  }
}

/** "45m", for the time half of the runs take at most. */
export const medianWords = (ms: number | null): string =>
  ms === null ? 'none ended' : shortElapsed(ms);
