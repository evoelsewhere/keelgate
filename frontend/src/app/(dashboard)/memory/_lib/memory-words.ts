/** What the console says about a memory: where it comes from, who wrote it and where it stands. */

import { APP_ROUTES } from '@keelgate/lib/routing/routes';
import { agentNameFromPrincipalId, fmtDay, plural } from '@keelgate/utils';
import type {
  Memory,
  MemoryListResponse,
  MemoryState,
  MemoryTrust,
  WaitingMemoriesResponse,
  WaitingOwner,
} from '@keelgate/shared/api';

/** How far the source is trusted, as the start of a sentence. */
export const TRUST_WORDS: Record<MemoryTrust, string> = {
  person: 'Written by a person',
  agent: 'From a run that a member or a schedule started',
  outside: 'From a run that somebody outside started or joined',
};

export const STATE_WORDS: Record<MemoryState, string> = {
  proposed: 'Waits for a person',
  active: 'In use',
  retired: 'Retired',
  rejected: 'Rejected',
};

export const UNDECIDED_WORDS = 'Nobody decided within 30 days';

/** Where a memory stands. A proposal says until when it waits, or that its time is up. */
export function standing(m: Memory, timeZone: string): string {
  if (m.undecided) return UNDECIDED_WORDS;
  if (m.state === 'proposed' && m.waits_until)
    return `Waits until ${fmtDay(m.waits_until, timeZone)}`;
  return STATE_WORDS[m.state];
}

/** The days a memory can be given, and those it gets when nobody chooses. */
export const DAYS = [30, 90, 180];
export const DEFAULT_DAYS = 90;
const MAX_DAYS = Math.max(...DAYS);

/** The days that a person who says "still true" gives a memory: never fewer than it has left. */
export function daysToConfirm(memory: Memory, now = Date.now()): number {
  const left = Math.ceil((Date.parse(memory.expires_at) - now) / 86_400_000);
  return Math.min(Math.max(DEFAULT_DAYS, left), MAX_DAYS);
}

/** The limits of keelgate-agents. The list names the first with each answer. */
export const MAX_TEXT = 500;
export const MAX_REASON = 500;
export const MAX_SOURCES = 5;
export const MAX_SOURCE = 500;

/** A length as the service counts it: characters, not the units of a JavaScript string. */
export const lengthOf = (text: string): number => [...text.trim()].length;

/** Who ended a memory that a run wrote, when nobody did. */
const ENDED_BY: Record<string, string> = {
  room: 'to make room for a newer one',
  wrong: 'since runs called it wrong',
};

/** "by Sam Lee", or why it went out of use by itself. */
export const endedBy = (decidedBy: string): string =>
  ENDED_BY[decidedBy] ?? `by ${whoIs(decidedBy)}`;

/** Whether a run wrote the memory in use and no person has approved or changed it since. */
export const isOfRun = (m: Memory): boolean =>
  m.state === 'active' && m.trust === 'agent' && m.author !== DREAM && m.decided_by === m.author;

/** The author of what the nightly tidying proposes. */
const DREAM = 'dream';

/** An author or a decider as the service names them: a person, an agent by its principal, or the tidying. */
export function whoIs(name: string): string {
  if (name === DREAM) return 'the nightly tidying';
  return agentNameFromPrincipalId(name) ?? (name || 'Not known');
}

/** Whether nobody has edited what the nightly tidying suggested. */
export const isSuggested = (memory: Memory): boolean => memory.author === DREAM;

/** `github.com/owner/name` as people write it. Another host stays. */
export const repositoryLabel = (repository: string): string =>
  repository.replace(/^github\.com\//, '');

/** Where the memories of an owner are kept and decided on: a repository, or the agent `slug`. */
export const ownerHref = (repository: string | undefined, slug: string): string =>
  repository
    ? APP_ROUTES.memory.repository(repository)
    : `${APP_ROUTES.agents.detail(slug)}?tab=memory`;

/** The name and the address of an agent or a repository with proposals. */
export const waitingOwner = (o: WaitingOwner) => ({
  name: o.repository ? repositoryLabel(o.repository) : o.agent_name || (o.agent_slug ?? ''),
  href: ownerHref(o.repository, o.agent_slug ?? ''),
});

/**
 * The one line about the proposals that the reader may decide on, or null without any. It leads to
 * their owner when there is one, and else to the list of them.
 */
export function toDecide(data: WaitingMemoriesResponse | null | undefined) {
  if (!data?.to_decide) return null;
  const owners = data.owners.filter((o) => o.can_decide);
  // The list may end before every owner is on it.
  const all = data.total <= data.owners.length;
  const only = all && owners.length === 1 ? owners[0] : undefined;
  const agents = owners.filter((o) => !o.repository).length;
  const kinds = [
    agents > 0 && plural(agents, 'agent', 'agents'),
    owners.length > agents && plural(owners.length - agents, 'repository', 'repositories'),
  ].filter(Boolean);
  const whose = only ? waitingOwner(only).name : all ? kinds.join(' and ') : 'many of your agents';
  return {
    count: data.to_decide,
    title: `${plural(data.to_decide, 'memory proposal', 'memory proposals')} to decide`,
    detail: `For ${whose}`,
    href: only ? waitingOwner(only).href : APP_ROUTES.memory.list,
    agentSlug: only?.agent_slug,
    oldestAt: owners[0]?.oldest_at,
  };
}

/** The memories that `memory` was written in place of. Those in use retire when it comes into use. */
export const replacedBy = (memory: Memory, all: Memory[]): Memory[] =>
  all.filter((m) => memory.replaces?.includes(m.id));

/** What the list says beside "In use": its limit, and what a run starts with once not every memory may fit. */
export function inUseWords(list: MemoryListResponse, inUse: Memory[], ofAgent: boolean): string {
  const { max_active: most, max_start: start, kept_for_repositories: kept } = list;
  const limit = `${inUse.length} of ${most} at most`;
  const sure = ofAgent ? start - kept : kept;
  if (inUse.length <= sure && !inUse.some((m) => m.left_out)) return limit;
  return ofAgent
    ? `${limit}. A run starts with ${start} at most, and memories of its repositories take ${kept} of the places first.`
    : `${limit}. A run starts with ${start} at most, those of its agent first, and ${kept} of the places are kept for repositories.`;
}

/** The start of a memory's text, to tell its buttons from those of the next one. */
export function memoryName(text: string): string {
  const line = text.trim().replace(/\s+/g, ' ');
  return line.length > 60 ? `${line.slice(0, 59)}…` : line;
}

/** The memories of one owner as the page groups them. */
export function groupsOf(memories: Memory[]) {
  return {
    waiting: memories.filter((m) => m.state === 'proposed' && !m.undecided),
    /** Nobody decided on them in time: they can be read and rejected. */
    undecided: memories.filter((m) => m.undecided),
    inUse: memories.filter((m) => m.state === 'active' && !m.expired),
    /** Their time is up: no run gets them until a person says that they are still true. */
    ended: memories.filter((m) => m.state === 'active' && m.expired),
    retired: memories.filter((m) => m.state === 'retired' || m.state === 'rejected'),
  };
}
