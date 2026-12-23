import { describe, expect, it } from 'vitest';
import { actionCount, groupActions } from './action-groups';

describe('groupActions', () => {
  it('lists each resource once with what can be done to it', () => {
    expect(groupActions(['contents:read', 'issues:read', 'contents:write'])).toEqual([
      { resource: 'contents', verbs: 'read, write' },
      { resource: 'issues', verbs: 'read' },
    ]);
  });

  it('splits at the last colon, and keeps an action with none whole', () => {
    expect(groupActions(['orders:lines:read', 'invoke'])).toEqual([
      { resource: 'invoke', verbs: 'allowed' },
      { resource: 'orders:lines', verbs: 'read' },
    ]);
  });
});

describe('actionCount', () => {
  it('counts in words', () => {
    expect(actionCount(0)).toBe('No actions');
    expect(actionCount(1)).toBe('1 action');
    expect(actionCount(22)).toBe('22 actions');
  });
});
