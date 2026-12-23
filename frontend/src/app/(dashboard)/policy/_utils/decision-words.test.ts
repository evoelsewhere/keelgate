import { describe, expect, it } from 'vitest';
import { decisionWords, scopeSources } from './decision-words';

const ROLES = [
  { role: 'ml-engineer', scopes: ['agents:read', 'agents:write'] },
  { role: 'support', scopes: ['agents:read'] },
];

const asked = { scope: 'agents:write', type: 'HUMAN' as const, role: '' };

describe('decisionWords', () => {
  it('names the grant or role that allows', () => {
    expect(decisionWords({ allow: true, reason: 'grant:agents:write' }, asked, ROLES)).toBe(
      'A grant holds agents:write.',
    );
    expect(decisionWords({ allow: true, reason: 'role:ml-engineer' }, asked, ROLES)).toBe(
      'The role ml-engineer holds agents:write.',
    );
  });

  it('names the missing scope and the roles that hold it when it denies', () => {
    const denied = { allow: false, reason: 'deny:no_matching_grant' };
    expect(decisionWords(denied, asked, ROLES)).toBe(
      'No grant of this person holds agents:write. Roles that hold it: ml-engineer.',
    );
    expect(decisionWords(denied, { ...asked, role: 'support' }, ROLES)).toMatch(
      /^Neither a grant of this person nor the role support holds agents:write\./,
    );
    expect(decisionWords(denied, { ...asked, scope: 'mcp:x:read' }, ROLES)).toMatch(
      /No role holds it\.$/,
    );
  });

  it('speaks of no roles for an agent, or when the page does not know them', () => {
    const denied = { allow: false, reason: 'deny:no_matching_grant' };
    expect(decisionWords(denied, { ...asked, type: 'AGENT' }, ROLES)).toBe(
      'No grant of this principal holds agents:write.',
    );
    expect(decisionWords(denied, asked, [])).toBe('No grant of this person holds agents:write.');
  });

  it('keeps a code it has no words for', () => {
    expect(decisionWords({ allow: false, reason: 'deny:something_new' }, asked, ROLES)).toBe(
      'deny:something_new',
    );
  });
});

describe('scopeSources', () => {
  it('says which roles and how many grants each scope comes from', () => {
    expect(
      scopeSources(['agents:write', 'agents:read'], ROLES, [
        { scopes: ['agents:read'] },
        { scopes: ['agents:read'] },
      ]),
    ).toEqual([
      { scope: 'agents:read', from: 'Role ml-engineer, Role support, 2 direct grants' },
      { scope: 'agents:write', from: 'Role ml-engineer' },
    ]);
  });
});
