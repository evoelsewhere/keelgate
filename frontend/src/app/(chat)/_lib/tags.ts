/**
 * What the console knows about the things a message tags: how they are asked for, drawn, sent and
 * refused. See docs/adr/2026-12-23-chat-composer.md.
 */

import type { IconName, MentionFieldValue, MentionGroup, MentionItem } from '@keelgate/hades';
import { ApiRoute } from '@keelgate/lib/routing';
import type { Mention, Mentionable, MentionablesResponse, MentionKind } from '@keelgate/shared/api';

/** The most tags one message may hold. */
export const MAX_TAGS = 20;

const KINDS: Record<MentionKind, { heading: string; icon: IconName }> = {
  skill: { heading: 'Skills', icon: 'file-code' },
  command: { heading: 'Commands', icon: 'square-terminal' },
  subagent: { heading: 'Subagents', icon: 'bot' },
  tool: { heading: 'Tools', icon: 'wrench' },
  repository: { heading: 'Repositories', icon: 'library' },
  object: { heading: 'Issues and pull requests', icon: 'circle-dot' },
  run: { heading: 'Runs', icon: 'play-circle' },
  agent: { heading: 'Agents', icon: 'bot' },
  file: { heading: 'Files', icon: 'file' },
};

export const tagIcon = (kind: MentionKind): IconName => KINDS[kind].icon;

/** A tag's key in the field. A kind holds no colon; an id may. */
export const tagKey = (kind: MentionKind, id: string) => `${kind}:${id}`;

function fromKey(key: string): { kind: MentionKind; id: string } {
  const colon = key.indexOf(':');
  return { kind: key.slice(0, colon) as MentionKind, id: key.slice(colon + 1) };
}

const itemOf = (item: Mentionable): MentionItem => ({
  id: tagKey(item.kind, item.id),
  label: item.label,
  detail: item.detail,
  icon: tagIcon(item.kind),
  unavailable: item.unavailable,
});

export async function fetchMentionables(
  agentTypeId: string,
  search: { q: string; kind?: MentionKind; run?: string | undefined },
  signal: AbortSignal,
): Promise<MentionablesResponse> {
  const query = new URLSearchParams({ q: search.q });
  if (search.kind) query.set('kind', search.kind);
  if (search.run) query.set('run', search.run);
  const res = await fetch(`${ApiRoute.agentTypes.mentionables(agentTypeId)}?${query}`, { signal });
  if (!res.ok) throw new Error(`mentionables: ${res.status}`);
  return (await res.json()) as MentionablesResponse;
}

export const toGroups = ({ groups }: MentionablesResponse): MentionGroup[] =>
  groups.map((group) => ({
    id: group.kind,
    heading: KINDS[group.kind].heading,
    items: (group.items ?? []).map(itemOf),
    notice: group.notice,
  }));

/** An address of a repository, an issue or a pull request has at least an owner and a name. */
const ADDRESS = /^https:\/\/[^\s/]+\/[^\s/]+\/[^\s]+$/;

/** The tag a pasted address stands for, or null when it is to stay an address. */
export async function tagOfAddress(
  agentTypeId: string,
  text: string,
  signal: AbortSignal,
): Promise<MentionItem | null> {
  if (!ADDRESS.test(text)) return null;
  const { groups } = await fetchMentionables(agentTypeId, { q: text }, signal);
  const hit = groups
    .filter((g) => g.kind === 'object' || g.kind === 'repository')
    .flatMap((g) => g.items ?? [])
    .find((item) => !item.unavailable);
  return hit ? itemOf(hit) : null;
}

/** The tags of a draft as a request sends them, each thing once. */
export function mentionsOf(value: MentionFieldValue): Mention[] {
  const seen = new Map<string, Mention>();
  for (const tag of value.mentions) {
    if (!seen.has(tag.id)) seen.set(tag.id, { ...fromKey(tag.id), label: tag.label });
  }
  return [...seen.values()];
}

/** The text as sent: without the space around it, with the tags counted from its new start. */
export function trimmed(value: MentionFieldValue): MentionFieldValue {
  const lead = value.text.length - value.text.trimStart().length;
  return {
    text: value.text.trim(),
    mentions: value.mentions.map((tag) => ({ ...tag, start: tag.start - lead })),
  };
}

/** Why a draft cannot be sent as it is, or null. */
export function sendBlocker(value: MentionFieldValue): string | null {
  const marked = value.mentions.find((tag) => tag.invalid);
  if (marked) return `Remove the marked tag “${marked.label}” to send. ${marked.invalid}`;
  return mentionsOf(value).length > MAX_TAGS ? `A message takes at most ${MAX_TAGS} tags.` : null;
}

export interface Refusal {
  /** The key of the refused tag. */
  key: string;
  label: string;
  reason: string;
}

/** The tag a 400 answer names, from its details. */
export function refusalOf(details: Record<string, unknown> | undefined): Refusal | null {
  const { kind, id, label, reason } = details ?? {};
  if (typeof kind !== 'string' || typeof id !== 'string' || typeof reason !== 'string') return null;
  return {
    key: tagKey(kind as MentionKind, id),
    label: typeof label === 'string' ? label : id,
    reason,
  };
}

export function markTag(value: MentionFieldValue, key: string, reason: string): MentionFieldValue {
  return {
    ...value,
    mentions: value.mentions.map((tag) => (tag.id === key ? { ...tag, invalid: reason } : tag)),
  };
}

export const refusalText = ({ label, reason }: Refusal) =>
  `“${label}” cannot be tagged: ${reason.replace(/\.$/, '')}.`;

/** The kinds whose whole list a search by name returns, so a missing name is a missing thing. */
const BY_NAME = new Set<MentionKind>(['skill', 'command', 'subagent', 'tool']);

/**
 * The tags of a draft that another agent cannot use, by key, with the reason. The send checks again, so
 * a tag that cannot be looked up here is left as it is.
 */
export async function unusableTags(
  agentTypeId: string,
  value: MentionFieldValue,
  signal: AbortSignal,
): Promise<Map<string, string>> {
  const out = new Map<string, string>();
  await Promise.all(
    mentionsOf(value).map(async ({ kind, id, label }) => {
      const answer = await fetchMentionables(agentTypeId, { q: label, kind }, signal);
      const items = answer.groups.find((g) => g.kind === kind)?.items ?? [];
      const found = items.find((item) => item.id === id);
      if (found?.unavailable) out.set(tagKey(kind, id), found.unavailable);
      else if (!found && BY_NAME.has(kind) && !answer.groups.some((g) => g.notice)) {
        out.set(tagKey(kind, id), 'This agent does not have it.');
      }
    }),
  );
  return out;
}
