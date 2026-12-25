import { describe, expect, it } from 'vitest';
import type { Integration, RunWithAttribution, Trigger } from '@keelgate/shared/api';
import { attentionItems } from './attention';

const NOW = Date.parse('2026-12-24T12:00:00Z');
const run = (id: string, over: Partial<RunWithAttribution>): RunWithAttribution => ({
  id,
  tenant_id: 't',
  agent_type_id: 'at',
  agent_name: 'Coder',
  agent_slug: 'coder',
  state: 'failed',
  instance_id: '',
  created_by: 'u',
  started_at: null,
  completed_at: '2026-12-24T11:00:00Z',
  created_at: '2026-12-24T10:00:00Z',
  updated_at: '2026-12-24T11:00:00Z',
  summary: 'Fix the build.',
  ...over,
});
const window = (spend_usd: number) => ({
  cadence: 'monthly' as const,
  limit_usd: 100,
  spend_usd,
  resets_at: '2027-01-01T00:00:00Z',
});

describe('attentionItems', () => {
  it('is empty when nothing is wrong', () => {
    expect(
      attentionItems(
        {
          triggers: [{ id: 't1', name: 'nightly', enabled: true } as Trigger],
          integrations: [{ name: 'gh', display_name: 'GH' } as Integration],
          budgets: [{ agent_slug: 'coder', windows: [window(79)] }],
        },
        NOW,
      ),
    ).toEqual([]);
  });

  it('names the fault of a connection, and warns of a token that ends soon', () => {
    const items = attentionItems(
      {
        integrations: [
          {
            name: 'gh',
            display_name: 'Example',
            fault: { kind: 'failing', reason: "GitHub refuses the App's key" },
          },
          {
            name: 'gh2',
            display_name: 'Second',
            fault: { kind: 'expiring', reason: 'The comment token expires in 5 days' },
          },
          { name: 'gh3', display_name: 'Third', check: { answered: false } },
        ] as Integration[],
      },
      NOW,
    );
    expect(items.map((i) => [i.title, i.tone, i.detail])).toEqual([
      ['Example', 'error', "GitHub refuses the App's key"],
      ['Second', 'degraded', 'The comment token expires in 5 days'],
    ]);
  });

  it('puts what waits first and links each entry to where it is dealt with', () => {
    const items = attentionItems(
      {
        waiting: [run('w', { state: 'idle', completed_at: null })],
        failed: [run('f', {}), run('b', { state: 'budget_exhausted' })],
        triggers: [
          { id: 't1', name: 'nightly', enabled: false, auto_paused_at: '2026-12-24T09:00:00Z' },
        ] as Trigger[],
        integrations: [
          { name: 'gh', display_name: 'Example', fault: { kind: 'failing', reason: 'Refused' } },
        ] as Integration[],
        budgets: [
          { agent_slug: 'coder', windows: [window(20), window(86)] },
          { agent_slug: 'triage', windows: [window(100)] },
        ],
      },
      NOW,
    );
    expect(items.map((i) => [i.id, i.tone, i.href])).toEqual([
      ['run:w', 'degraded', '/agents/coder/runs/w'],
      ['trigger:t1', 'error', '/triggers?trigger=t1'],
      ['integration:gh', 'error', '/integrations/gh'],
      ['budget:coder', 'degraded', '/agents/coder'],
      ['budget:triage', 'error', '/agents/triage'],
      ['run:f', 'error', '/agents/coder/runs/f'],
      ['run:b', 'error', '/agents/coder/runs/b'],
    ]);
    expect(items[3]!.title).toBe('coder has used 86% of its monthly budget');
    expect(items[6]!.detail).toBe('Coder stopped at its budget');
  });

  it('leaves out runs that failed more than a day ago', () => {
    const old = run('old', { completed_at: '2026-12-23T11:00:00Z' });
    expect(attentionItems({ failed: [old] }, NOW)).toEqual([]);
  });

  it('leaves out a trigger a person turned on again', () => {
    const resumed = { id: 't', name: 'n', enabled: true, auto_paused_at: 'x' } as Trigger;
    expect(attentionItems({ triggers: [resumed] }, NOW)).toEqual([]);
  });
});
