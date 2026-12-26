import { describe, expect, it } from 'vitest';
import { changeWords, fieldList, hasDetails, listsOf } from './config-changes';

describe('changeWords', () => {
  it('says each text change with what it was and is', () => {
    expect(changeWords({ field: 'instructions', before: 'a', after: 'b' })).toBe(
      'Instructions changed',
    );
    expect(changeWords({ field: 'instructions', after: 'b' })).toBe('Instructions added');
    expect(changeWords({ field: 'model', before: 'x', after: 'y' })).toBe(
      'Model changed from x to y',
    );
    expect(changeWords({ field: 'reasoning_effort', before: 'high' })).toBe(
      "Effort changed from High to the model's default",
    );
    expect(changeWords({ field: 'framework', before: 'claude-code', after: 'codex' })).toBe(
      'Harness changed from Claude Code to Codex',
    );
    expect(changeWords({ field: 'repository_content', before: 'on', after: 'off' })).toBe(
      'Use what the repository brings turned off',
    );
  });

  it('counts a list', () => {
    expect(changeWords({ field: 'hosts', added: ['a', 'b'], removed: ['c'] })).toBe(
      'Hosts: 2 added, 1 removed',
    );
  });

  it('says something of a field it does not know', () => {
    expect(changeWords({ field: 'new_one' as never, added: ['a'] })).toBe(
      'Other settings: 1 added',
    );
    expect(changeWords({ field: 'other' })).toBe('A limit or a setting of the install changed');
  });
});

describe('listsOf', () => {
  it('reads a skill at another commit as updated', () => {
    const change = {
      field: 'skills' as const,
      added: ['s:a@2', 's:new@1'],
      removed: ['s:a@1', 's:old@1'],
    };
    expect(listsOf(change)).toEqual({
      added: ['s:new@1'],
      removed: ['s:old@1'],
      updated: [{ name: 's:a', from: '1', to: '2' }],
    });
    expect(changeWords(change)).toBe('Skills: 1 added, 1 removed, 1 updated');
  });

  it('leaves other lists as they are', () => {
    expect(listsOf({ field: 'hosts', added: ['a@2'], removed: ['a@1'] }).updated).toEqual([]);
  });
});

it('hasDetails is true for a text to compare and a list', () => {
  expect(hasDetails({ field: 'instructions', after: 'b' })).toBe(true);
  expect(hasDetails({ field: 'scopes', removed: ['x'] })).toBe(true);
  expect(hasDetails({ field: 'model', after: 'b' })).toBe(false);
});

it('fieldList joins the names of fields', () => {
  expect(fieldList(['instructions', 'model', 'mcp_tools'])).toBe(
    'instructions, model and MCP tools',
  );
  expect(fieldList(['skills'])).toBe('skills');
});
