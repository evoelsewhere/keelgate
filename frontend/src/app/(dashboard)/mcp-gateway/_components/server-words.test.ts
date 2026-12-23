import { describe, expect, it } from 'vitest';
import { actsAs, healthOf, needsAttention, toolCount } from './server-words';

const NOW = Date.parse('2026-12-23T12:00:00Z');
const ago = (minutes: number) => new Date(NOW - minutes * 60_000).toISOString();

describe('healthOf', () => {
  it('says healthy, with when it was read', () => {
    expect(healthOf({ status: 'healthy', last_synced: ago(12) }, NOW)).toEqual({
      label: 'Healthy',
      dot: 'healthy',
      detail: 'Last read 12m ago',
    });
  });

  it('says since when a stale server has not been read', () => {
    expect(healthOf({ status: 'stale', last_synced: ago(30 * 60) }, NOW)).toMatchObject({
      label: 'Stale',
      detail: 'Last read 1d ago',
    });
  });

  it('says why nothing is known', () => {
    expect(healthOf({ status: 'unknown', last_synced: '' }, NOW).detail).toBe('Never read');
    expect(healthOf({ status: 'unknown', last_synced: ago(1) }, NOW).detail).toBe('No tools yet');
  });
});

describe('server words', () => {
  it('reads identity, attention and counts', () => {
    expect(actsAs({ caller_identity: 'forward' })).toBe('You');
    expect(actsAs({ caller_identity: 'none' })).toBe('Itself');
    expect(needsAttention({ status: 'unknown' })).toBe(true);
    expect(needsAttention({ status: 'healthy' })).toBe(false);
    expect(toolCount(1)).toBe('1 tool');
    expect(toolCount(1234)).toBe('1,234 tools');
  });
});
