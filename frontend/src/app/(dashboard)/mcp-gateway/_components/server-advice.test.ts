import { describe, expect, it } from 'vitest';
import { adviceFor } from './server-advice';

const health = { label: 'Stale', dot: 'degraded', detail: 'Last read 1d ago' } as const;

describe('adviceFor', () => {
  it('has nothing to say of a healthy server', () => {
    expect(adviceFor({ status: 'healthy', last_synced: 'x', tool_count: 3 }, health)).toBeNull();
  });

  it('says what a stale, an empty and an unread server mean', () => {
    expect(adviceFor({ status: 'stale', last_synced: 'x', tool_count: 3 }, health)).toContain(
      '(last read 1d ago), so a tool here may be gone or a call may fail',
    );
    expect(adviceFor({ status: 'unknown', last_synced: 'x', tool_count: 0 }, health)).toContain(
      'reports no tools',
    );
    expect(adviceFor({ status: 'unknown', last_synced: '', tool_count: 0 }, health)).toContain(
      'never read this server',
    );
  });
});
