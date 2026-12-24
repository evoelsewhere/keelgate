import { describe, expect, it } from 'vitest';
import { splitMarkdown } from './split-markdown';

describe('splitMarkdown', () => {
  it('cuts between paragraphs, headings and code', () => {
    expect(splitMarkdown('One\ntwo\n\n## Three\n\n```go\na\n\nb\n```\n\nFour')).toEqual([
      'One\ntwo\n\n',
      '## Three\n\n',
      '```go\na\n\nb\n```\n\n',
      'Four',
    ]);
  });

  it.each([
    ['a list with empty lines', '1. One\n\n2. Two\n\n   more\n\n- three'],
    ['a list item that is not one yet', '- One\n\n2'],
    ['a quote', '> One\n\n> Two'],
    ['a table after its lead', 'Lead\n\n| a | b |'],
    ['an open fence', '~~~\nOne\n\nTwo'],
    ['a longer fence around a shorter one', '````\n```\n\nOne\n```\n\nTwo'],
    ['a definition', 'See [one]\n\n[one]: https://example.com'],
  ])('keeps %s together', (_name, text) => {
    expect(splitMarkdown(text)).toEqual([text]);
  });

  it('never changes a finished block, and always holds the whole text', () => {
    const text = 'Lead.\n\n1. One\n2. Two\n\nMore `code`.\n\n```\nx\n\ny\n```\n\nEnd **here**.\n';
    let before: string[] = [];
    for (let i = 0; i <= text.length; i++) {
      const now = splitMarkdown(text.slice(0, i));
      expect(now.join('')).toBe(text.slice(0, i));
      expect(now.slice(0, Math.max(before.length - 1, 0))).toEqual(before.slice(0, -1));
      before = now;
    }
    // The list stays with the paragraph that leads to it.
    expect(before).toHaveLength(4);
  });
});
