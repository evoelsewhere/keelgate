/** What the console says about a memory: where it comes from, who wrote it and where it stands. */

import { agentNameFromPrincipalId } from '@keelgate/utils';
import type { Memory, MemoryListResponse, MemoryState, MemoryTrust } from '@keelgate/shared/api';

/** How far the source is trusted, as the start of a sentence. */
export const TRUST_WORDS: Record<MemoryTrust, string> = {
  person: 'Written by a person',
  agent: 'From a run that a member or a schedule started',
  outside: 'From a run that somebody outside started',
};

export const STATE_WORDS: Record<MemoryState, string> = {
  proposed: 'Waits for a person',
  active: 'In use',
  retired: 'Retired',
  rejected: 'Rejected',
};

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
    waiting: memories.filter((m) => m.state === 'proposed'),
    inUse: memories.filter((m) => m.state === 'active' && !m.expired),
    /** Their time is up: no run gets them until a person says that they are still true. */
    ended: memories.filter((m) => m.state === 'active' && m.expired),
    retired: memories.filter((m) => m.state === 'retired' || m.state === 'rejected'),
  };
}
