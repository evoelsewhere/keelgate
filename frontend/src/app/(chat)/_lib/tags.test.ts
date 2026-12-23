import { afterEach, describe, expect, it, vi } from 'vitest';
import type { MentionFieldValue } from '@keelgate/hades';
import {
  markTag,
  mentionsOf,
  refusalOf,
  refusalText,
  sendBlocker,
  tagOfAddress,
  trimmed,
  unusableTags,
} from './tags';

const DRAFT: MentionFieldValue = {
  text: '  Use @review on @review',
  mentions: [
    { id: 'skill:platform/review', label: 'review', start: 6 },
    { id: 'skill:platform/review', label: 'review', start: 17 },
  ],
};

const answer = (groups: unknown) => {
  const fetch = vi.fn<(url: string) => Promise<Response>>(async () => Response.json({ groups }));
  vi.stubGlobal('fetch', fetch);
  return fetch;
};
const signal = new AbortController().signal;

afterEach(() => vi.unstubAllGlobals());

describe('the tags of a draft', () => {
  it('are sent once each, with the kind and the id apart', () => {
    expect(mentionsOf(DRAFT)).toEqual([{ kind: 'skill', id: 'platform/review', label: 'review' }]);
    expect(
      mentionsOf({
        text: '@a',
        mentions: [{ id: 'object:github:a/b#1', label: 'a', start: 0 }],
      })[0],
    ).toEqual({ kind: 'object', id: 'github:a/b#1', label: 'a' });
  });

  it('keep their places when the space around the text is cut', () => {
    expect(trimmed(DRAFT).mentions.map((m) => m.start)).toEqual([4, 15]);
  });

  it('block the send while one is marked, and past twenty', () => {
    expect(sendBlocker(DRAFT)).toBeNull();
    expect(sendBlocker(markTag(DRAFT, 'skill:platform/review', 'Gone.'))).toBe(
      'Remove the marked tag “review” to send. Gone.',
    );
    const many = Array.from({ length: 21 }, (_, i) => ({
      id: `run:${i}`,
      label: 'r',
      start: i * 3,
    }));
    expect(sendBlocker({ text: '', mentions: many })).toBe('A message takes at most 20 tags.');
  });

  it('are named by a refusal', () => {
    const refusal = refusalOf({
      kind: 'tool',
      id: 'mcp:jira',
      label: 'jira',
      reason: 'no access.',
    });
    expect(refusal?.key).toBe('tool:mcp:jira');
    expect(refusalText(refusal!)).toBe('“jira” cannot be tagged: no access.');
    expect(refusalOf(undefined)).toBeNull();
  });
});

describe('a pasted address', () => {
  it('becomes the repository or object the platform knows it as', async () => {
    const fetch = answer([
      { kind: 'object', items: [{ kind: 'object', id: 'github:a/b#2', label: 'b#2' }] },
    ]);
    await expect(
      tagOfAddress('at-1', 'https://github.com/a/b/pull/2', signal),
    ).resolves.toMatchObject({ id: 'object:github:a/b#2', label: 'b#2' });
    expect(fetch.mock.calls[0]![0]).toContain('/agents/types/at-1/mentionables?q=https');
  });

  it('stays an address when the agent cannot use it, and is not asked about when it is not one', async () => {
    const fetch = answer([
      {
        kind: 'repository',
        items: [{ kind: 'repository', id: 'x', label: 'x', unavailable: 'No access' }],
      },
    ]);
    await expect(tagOfAddress('at-1', 'https://github.com/a/b', signal)).resolves.toBeNull();
    await expect(tagOfAddress('at-1', 'https://example.com', signal)).resolves.toBeNull();
    await expect(tagOfAddress('at-1', 'see https://github.com/a/b', signal)).resolves.toBeNull();
    expect(fetch).toHaveBeenCalledTimes(1);
  });
});

describe('tags of another agent', () => {
  it('are marked when it does not have the skill or says why it cannot use it', async () => {
    answer([]);
    await expect(unusableTags('at-2', DRAFT, signal)).resolves.toEqual(
      new Map([['skill:platform/review', 'This agent does not have it.']]),
    );
  });

  it('are left to the send when a search by name cannot tell', async () => {
    answer([]);
    const draft = { text: '@a', mentions: [{ id: 'run:1', label: 'a', start: 0 }] };
    await expect(unusableTags('at-2', draft, signal)).resolves.toEqual(new Map());
  });
});
