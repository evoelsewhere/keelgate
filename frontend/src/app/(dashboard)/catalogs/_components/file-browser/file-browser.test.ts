import { describe, expect, it } from 'vitest';
import { highlight, HIGHLIGHT_LINE_LIMIT, languageOf } from './highlight';
import { linkTarget, withoutFrontmatter } from './markdown';
import { buildTree, flatten } from './tree';

const file = (path: string, size = 1) => ({ path, size });

describe('buildTree', () => {
  it('puts the entry file first, then folders, then files, with counts and sizes', () => {
    const tree = buildTree([file('b.txt'), file('a/x/1', 3), file('a/2', 4), file('SKILL.md')]);
    expect(tree.map((n) => n.name)).toEqual(['SKILL.md', 'a', 'b.txt']);
    expect(tree[1]).toMatchObject({ kind: 'folder', count: 2, size: 7 });
  });

  it('flattens only the open folders', () => {
    const tree = buildTree([file('a/b/c'), file('d')]);
    expect(flatten(tree, () => false).map((r) => r.node.path)).toEqual(['a', 'd']);
    expect(flatten(tree, () => true).map((r) => [r.node.path, r.level])).toEqual([
      ['a', 1],
      ['a/b', 2],
      ['a/b/c', 3],
      ['d', 1],
    ]);
  });
});

const marked = (source: string, language: string) =>
  highlight(source, language).map((line) =>
    line.filter((t) => t.kind).map((t) => `${t.kind}:${t.text}`),
  );

describe('highlight', () => {
  it.each([
    [
      'sh',
      'if [ $# -gt 1 ]; then # no',
      ['keyword:if', 'number:1', 'keyword:then', 'comment:# no'],
    ],
    ['python', 'def f(): return "a#b"', ['keyword:def', 'keyword:return', 'string:"a#b"']],
    ['script', "const a = 'x'; // y", ['keyword:const', "string:'x'", 'comment:// y']],
    ['json', '{"a": "b", "n": -2}', ['keyword:"a"', 'string:"b"', 'keyword:"n"', 'number:-2']],
    ['yaml', 'key: true # c', ['keyword:key', 'keyword:true', 'comment:# c']],
    ['toml', 'name = "x"', ['keyword:name', 'string:"x"']],
    ['go', 'func main() {}', ['keyword:func']],
    ['html', '<a href="x">', ['keyword:<a', 'string:"x"', 'keyword:>']],
    ['css', 'a { width: 1px; }', ['keyword:width', 'number:1px']],
  ])('marks %s', (language, source, want) => {
    expect(marked(source, language)[0]).toEqual(want);
  });

  it('keeps the kind of a comment over several lines and loses no character', () => {
    const source = '/* a\nb */\nx';
    const lines = highlight(source, 'script');
    expect(lines.map((l) => l.map((t) => t.text).join('')).join('\n')).toBe(source);
    expect(lines[1]![0]).toMatchObject({ kind: 'comment' });
  });

  it('draws a long file plain', () => {
    const lines = highlight('if x\n'.repeat(HIGHLIGHT_LINE_LIMIT + 1), 'sh');
    expect(lines.every((l) => l.every((t) => !t.kind))).toBe(true);
  });

  it('reads an unterminated megabyte in one pass', () => {
    const started = performance.now();
    highlight(`${'"\\'.repeat(200_000)}${"'".repeat(200_000)}`, 'script');
    expect(performance.now() - started).toBeLessThan(2000);
  });

  it.each([
    ['a/b.py', '', 'python'],
    ['bin/tool', '#!/usr/bin/env bash\n', 'sh'],
    ['bin/tool', '#!/usr/bin/python3\n', 'python'],
    ['LICENSE', '', undefined],
  ])('takes the language of %s', (path, content, want) => {
    expect(languageOf(path, content)).toBe(want);
  });
});

describe('linkTarget', () => {
  const files = new Set(['references/guide.md', 'SKILL.md', 'a b.md']);
  it.each([
    ['https://example.com', 'SKILL.md', { url: 'https://example.com' }],
    ['references/guide.md#top', 'SKILL.md', { file: 'references/guide.md' }],
    ['../SKILL.md', 'references/guide.md', { file: 'SKILL.md' }],
    ['a%20b.md', 'SKILL.md', { file: 'a b.md' }],
    ['../../SKILL.md', 'references/guide.md', undefined],
    ['javascript:alert(1)', 'SKILL.md', undefined],
    ['mailto:a@example.com', 'SKILL.md', undefined],
    ['//example.com/x', 'SKILL.md', undefined],
    ['missing.md', 'SKILL.md', undefined],
  ])('resolves %s from %s', (href, from, want) => {
    expect(linkTarget(href, from, files)).toEqual(want);
  });

  it('drops the frontmatter', () => {
    expect(withoutFrontmatter('---\na: 1\n---\n\n# T\n')).toBe('# T\n');
  });
});
