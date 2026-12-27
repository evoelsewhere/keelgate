import { describe, expect, it } from 'vitest';
import { memory } from '../_components/memory-mock-data';
import { changeOf, draftOf, problemsOf, rebase, writeOf } from './memory-form';
import { daysToConfirm, groupsOf, lengthOf, whoIs } from './memory-words';

describe('changeOf', () => {
  it('sends the version and only what changed', () => {
    const m = memory({ version: 3 });
    expect(changeOf(m, { ...draftOf(m), text: ' New text ' })).toEqual({
      version: 3,
      text: 'New text',
    });
    expect(changeOf(m, draftOf(m))).toBeNull();
    expect(changeOf(m, { ...draftOf(m), days: '180' })).toEqual({
      version: 3,
      expires_in_days: 180,
    });
  });

  it('accepts a proposal, edited or not', () => {
    const m = memory({ state: 'proposed' });
    expect(changeOf(m, draftOf(m))).toEqual({
      version: 1,
      decision: 'accept',
      expires_in_days: 90,
    });
  });

  it('gives one that ended a new end', () => {
    expect(draftOf(memory({ expired: true })).days).toBe('90');
  });
});

describe('rebase', () => {
  it('keeps what was typed and takes the rest from the newer copy', () => {
    const seen = memory();
    const now = memory({ version: 2, text: 'Theirs', reason: 'Their reason' });
    const next = rebase({ ...draftOf(seen), text: 'Mine' }, seen, now);
    expect(next).toMatchObject({ text: 'Mine', reason: 'Their reason' });
    expect(changeOf(now, next)).toEqual({ version: 2, text: 'Mine' });
  });
});

describe('problemsOf', () => {
  const draft = { ...draftOf(), text: 'A note' };

  it('names each limit at its field', () => {
    expect(problemsOf(draft, 500, false)).toEqual({});
    expect(problemsOf({ ...draft, text: ' ' }, 500, false).text).toBe('Required.');
    expect(problemsOf({ ...draft, text: 'x'.repeat(501) }, 500, false).text).toMatch(/500/);
    expect(problemsOf({ ...draft, reason: 'x'.repeat(501) }, 500, false).reason).toMatch(/500/);
    expect(problemsOf({ ...draft, sources: '1\n2\n3\n4\n5\n6' }, 500, false).sources).toMatch(/6/);
    expect(problemsOf({ ...draft, sources: '1\n\n1\n2\n3\n4\n5' }, 500, false)).toEqual({});
  });

  it.each([
    ['example-org/platform', true],
    ['gitlab.example.com/tools/notes', true],
    ['https://github.com/example-org/platform', true],
    ['platform', false],
    ['', false],
  ])('takes the repository %j: %s', (repository, ok) => {
    expect('repository' in problemsOf({ ...draft, repository }, 500, true)).toBe(!ok);
  });
});

it('writeOf names the owner, or the repository that was typed', () => {
  const draft = { ...draftOf(), text: 'A note', sources: 'a\nb', days: '30' };
  const body = { text: 'A note', reason: '', sources: ['a', 'b'], expires_in_days: 30 };
  expect(writeOf(draft, { agent_type_id: 'at-1' })).toEqual({ agent_type_id: 'at-1', ...body });
  expect(writeOf({ ...draft, repository: ' o/n ' }, null)).toEqual({ repository: 'o/n', ...body });
});

it.each([
  [178.2, 179],
  [180, 180],
  [180.4, 180],
  [90.5, 91],
  [64, 90],
  [-4, 90],
])('a memory with %d days left is confirmed for %d', (left, days) => {
  const now = Date.parse('2026-12-28T00:00:00Z');
  const expires_at = new Date(now + left * 86_400_000).toISOString();
  expect(daysToConfirm(memory({ expires_at }), now)).toBe(days);
});

it('counts characters as the service does', () => {
  expect(lengthOf(' 👍é ')).toBe(2);
});

it('groups an ended memory apart from those in use', () => {
  const groups = groupsOf([memory(), memory({ id: 'e', expired: true })]);
  expect(groups.inUse).toHaveLength(1);
  expect(groups.ended.map((m) => m.id)).toEqual(['e']);
});

it('names people, agents and the tidying', () => {
  expect(whoIs('Dana Whitfield')).toBe('Dana Whitfield');
  expect(whoIs('agent:t/code-reviewer')).toBe('code-reviewer');
  expect(whoIs('dream')).toBe('the nightly tidying');
});
