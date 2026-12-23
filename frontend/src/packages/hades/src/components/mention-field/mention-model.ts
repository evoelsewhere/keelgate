/** @tier 1 — Zero keelgate domain knowledge. The pure text-and-tag model behind MentionField. */

import type { IconName } from '../icon';

/** One tag in the text. The text holds "@" and the label at `start`. */
export interface MentionFieldTag {
  /** The caller's key for the tagged thing. */
  id: string;
  label: string;
  /** Offset of the "@" in the text. */
  start: number;
  icon?: IconName | undefined;
  /** Why the tag cannot be sent; it is marked and says so on hover. */
  invalid?: string | undefined;
}

export interface MentionFieldValue {
  text: string;
  /** In the order they stand in the text. */
  mentions: MentionFieldTag[];
}

export const EMPTY_MENTION_VALUE: MentionFieldValue = { text: '', mentions: [] };

export const tagText = (label: string) => `@${label}`;
export const tagEnd = (tag: MentionFieldTag) => tag.start + tagText(tag.label).length;

/**
 * Replaces a range with text and, within that text, tags. A range that cuts into a tag takes the whole
 * tag, since a tag is one thing. Returns the new value and the caret after the inserted text.
 */
export function splice(
  value: MentionFieldValue,
  start: number,
  end: number,
  insert: string,
  inserted: MentionFieldTag[] = [],
): { value: MentionFieldValue; caret: number } {
  let from = Math.max(0, Math.min(start, end, value.text.length));
  let to = Math.min(value.text.length, Math.max(start, end, 0));
  for (const tag of value.mentions) {
    if (from > tag.start && from < tagEnd(tag)) from = tag.start;
    if (to > tag.start && to < tagEnd(tag)) to = tagEnd(tag);
  }
  const shift = insert.length - (to - from);
  return {
    value: {
      text: value.text.slice(0, from) + insert + value.text.slice(to),
      mentions: [
        ...value.mentions.filter((tag) => tagEnd(tag) <= from),
        ...inserted.map((tag) => ({ ...tag, start: tag.start + from })),
        ...value.mentions
          .filter((tag) => tag.start >= to && tagEnd(tag) > from)
          .map((tag) => ({ ...tag, start: tag.start + shift })),
      ],
    },
    caret: from + insert.length,
  };
}

export const tagEndingAt = (value: MentionFieldValue, offset: number) =>
  value.mentions.find((tag) => tagEnd(tag) === offset);

export const tagStartingAt = (value: MentionFieldValue, offset: number) =>
  value.mentions.find((tag) => tag.start === offset);

/** Whether a range covers any part of a tag. */
export const touchesTag = (value: MentionFieldValue, start: number, end: number) =>
  value.mentions.some((tag) => start < tagEnd(tag) && end > tag.start);

/** A search longer than this is prose that happens to follow an "@". */
const MAX_QUERY = 80;

/**
 * The search being typed at the caret: an "@" that opens a word, and what follows it up to the caret.
 * Names hold spaces, in Vietnamese most of all, so a space does not end the search; two do.
 */
export function findTrigger(
  value: MentionFieldValue,
  caret: number,
): { at: number; query: string } | null {
  const { text } = value;
  for (let at = caret - 1; at >= 0 && caret - at <= MAX_QUERY + 1; at--) {
    const char = text[at];
    if (char === '\n' || value.mentions.some((tag) => at >= tag.start && at < tagEnd(tag))) {
      return null;
    }
    if (char !== '@') continue;
    if (at > 0 && !/[\s([{"']/.test(text[at - 1]!)) return null;
    const query = text.slice(at + 1, caret);
    if (/^\s|\s\s/.test(query)) return null;
    return { at, query };
  }
  return null;
}

/** Splits sent text at the "@label" of each tag, for drawing the tags of a message. */
export function splitMentions(
  text: string,
  labels: readonly string[],
): (string | { label: string; index: number })[] {
  // The longest label first, so a label that begins another does not take its place.
  const order = labels
    .map((label, index) => ({ label, index }))
    .sort((a, b) => b.label.length - a.label.length);
  const parts: (string | { label: string; index: number })[] = [];
  let plain = '';
  for (let i = 0; i < text.length;) {
    const hit = text[i] === '@' && order.find((o) => text.startsWith(o.label, i + 1));
    if (hit) {
      if (plain) parts.push(plain);
      parts.push({ label: hit.label, index: hit.index });
      plain = '';
      i += hit.label.length + 1;
    } else {
      plain += text[i];
      i++;
    }
  }
  if (plain) parts.push(plain);
  return parts;
}
