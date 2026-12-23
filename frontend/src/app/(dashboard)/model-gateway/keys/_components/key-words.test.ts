import { describe, expect, it } from 'vitest';
import { keyStatus, lastUsedWords, permissionWords, shortScope } from './key-words';

const NOW = Date.parse('2026-12-23T12:00:00Z');
const inDays = (days: number) => new Date(NOW + days * 86_400_000).toISOString();

describe('keyStatus', () => {
  it.each([
    [{ expires_at: inDays(200), revoked_at: null }, 'active', 'Active'],
    [{ expires_at: inDays(14.5), revoked_at: null }, 'active', 'Active'],
    [{ expires_at: inDays(14), revoked_at: null }, 'expiring', 'Expires in 14 days'],
    [{ expires_at: inDays(4.2), revoked_at: null }, 'expiring', 'Expires in 5 days'],
    [{ expires_at: inDays(0.1), revoked_at: null }, 'expiring', 'Expires in 1 day'],
    [{ expires_at: inDays(-1), revoked_at: null }, 'expired', 'Expired'],
    [{ expires_at: inDays(30), revoked_at: inDays(-1) }, 'revoked', 'Revoked'],
  ])('reads %j as %s', (key, state, label) => {
    expect(keyStatus(key, NOW)).toMatchObject({ state, label });
  });
});

describe('permissions', () => {
  it('writes a scope as its short name', () => {
    expect(shortScope('inference:chat')).toBe('chat');
    expect(shortScope('mcp:github:issues.read:use')).toBe('github issues.read');
    expect(shortScope('agents:runs:write')).toBe('runs write');
    expect(shortScope('admin')).toBe('admin');
  });

  it('names two and counts the rest', () => {
    expect(permissionWords(['inference:chat', 'inference:embeddings', 'a:b', 'c:d'])).toBe(
      'chat, embeddings +2',
    );
    expect(permissionWords(['inference:chat'])).toBe('chat');
    expect(permissionWords([])).toBe('None');
  });
});

describe('lastUsedWords', () => {
  it('says today and yesterday in the reader’s time zone, else the date', () => {
    expect(lastUsedWords('2026-12-23T01:00:00Z', NOW, 'UTC')).toBe('Today');
    expect(lastUsedWords('2026-12-22T23:00:00Z', NOW, 'UTC')).toBe('Yesterday');
    // 23:00 UTC on the 22nd is already the 23rd in Tokyo.
    expect(lastUsedWords('2026-12-22T23:00:00Z', NOW, 'Asia/Tokyo')).toBe('Today');
    expect(lastUsedWords('2026-12-01T00:00:00Z', NOW, 'UTC')).toBe('Dec 1, 2026');
    expect(lastUsedWords(undefined, NOW, 'UTC')).toBe('Never');
  });
});
