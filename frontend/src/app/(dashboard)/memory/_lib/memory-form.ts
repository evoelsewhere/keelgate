/** What a person types about a memory, and the request it becomes. */

import type {
  Memory,
  MemoryBody,
  MemoryChange,
  MemoryOwner,
  MemoryWrite,
} from '@keelgate/shared/api';
import { DEFAULT_DAYS, MAX_REASON, MAX_SOURCE, MAX_SOURCES, lengthOf } from './memory-words';

export interface MemoryDraft {
  /** Asked for only when the form has no owner. */
  repository: string;
  text: string;
  reason: string;
  /** One source on each line. */
  sources: string;
  /** Empty keeps the end the memory has. */
  days: string;
}

export type MemoryProblems = Partial<Record<'repository' | 'text' | 'reason' | 'sources', string>>;

/** An edit of a memory in use keeps its end. Any other memory comes into use and gets a new one. */
const keepsEnd = (memory: Memory) => memory.state === 'active' && !memory.expired;

export function draftOf(memory?: Memory): MemoryDraft {
  return {
    repository: '',
    text: memory?.text ?? '',
    reason: memory?.reason ?? '',
    sources: memory?.sources.join('\n') ?? '',
    days: memory && keepsEnd(memory) ? '' : String(DEFAULT_DAYS),
  };
}

export function bodyOf(draft: MemoryDraft): MemoryBody {
  const sources = draft.sources.split('\n').flatMap((line) => line.trim() || []);
  return {
    text: draft.text.trim(),
    reason: draft.reason.trim(),
    sources: [...new Set(sources)],
  };
}

/** `owner/name`, or the same with a host before it, as a person may paste it from the browser. */
const REPOSITORY = /^(https:\/\/)?([\w.-]+\/){1,2}[\w.-]+\/?$/;

export function problemsOf(draft: MemoryDraft, maxText: number, asksRepository: boolean) {
  const body = bodyOf(draft);
  const problems: MemoryProblems = {};
  if (asksRepository && !REPOSITORY.test(draft.repository.trim()))
    problems.repository = 'Write it as owner/name.';
  if (!body.text) problems.text = 'Required.';
  else if (lengthOf(body.text) > maxText) problems.text = `Shorten it to ${maxText} characters.`;
  if (lengthOf(body.reason) > MAX_REASON)
    problems.reason = `Shorten it to ${MAX_REASON} characters.`;
  if (body.sources.length > MAX_SOURCES)
    problems.sources = `${MAX_SOURCES} sources are the most. There are ${body.sources.length}.`;
  else if (body.sources.some((source) => lengthOf(source) > MAX_SOURCE))
    problems.sources = `Shorten each source to ${MAX_SOURCE} characters.`;
  return problems;
}

export const writeOf = (draft: MemoryDraft, owner: MemoryOwner | null): MemoryWrite => ({
  ...(owner ?? { repository: draft.repository.trim() }),
  ...bodyOf(draft),
  expires_in_days: Number(draft.days) || DEFAULT_DAYS,
});

/** What a save decides besides the text. The service takes no edit of a memory that is out of use. */
const DECISION: Partial<Record<Memory['state'], MemoryChange['decision']>> = {
  proposed: 'accept',
  retired: 'restore',
  rejected: 'restore',
};

/**
 * The change that makes `memory` what the draft says, or null when it says so already. A proposal is
 * accepted with it, and a memory that is out of use comes back.
 */
export function changeOf(memory: Memory, draft: MemoryDraft): MemoryChange | null {
  const body = bodyOf(draft);
  const change: MemoryChange = {
    version: memory.version,
    ...(DECISION[memory.state] && { decision: DECISION[memory.state] }),
    ...(body.text !== memory.text && { text: body.text }),
    ...(body.reason !== memory.reason && { reason: body.reason }),
    ...(body.sources.join('\n') !== memory.sources.join('\n') && { sources: body.sources }),
    ...(draft.days && { expires_in_days: Number(draft.days) }),
  };
  return Object.keys(change).length > 1 ? change : null;
}

/** What was typed, over a newer copy of the memory: a field the person left alone takes the new text. */
export function rebase(draft: MemoryDraft, seen: Memory, now: Memory): MemoryDraft {
  const before = draftOf(seen);
  const after = draftOf(now);
  const pick = (key: keyof MemoryDraft) => (draft[key] === before[key] ? after[key] : draft[key]);
  return {
    repository: draft.repository,
    text: pick('text'),
    reason: pick('reason'),
    sources: pick('sources'),
    days: pick('days'),
  };
}
