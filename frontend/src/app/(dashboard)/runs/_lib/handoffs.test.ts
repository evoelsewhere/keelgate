import { describe, expect, it } from 'vitest';
import type { RunHandoff, RunState, RunWithAttribution } from '@keelgate/shared/api';
import { handoffsOf, keepHandoffs, trailOf } from './handoffs';

const at = (minute: number) => new Date(Date.UTC(2026, 11, 24, 10, minute)).toISOString();

const run = (id: string, minute: number, over = true, chain = 'c1') =>
  ({
    id,
    agent_slug: id,
    agent_name: id.toUpperCase(),
    state: 'completed',
    created_at: at(minute),
    link_chain_id: chain,
    ...(over && { handed_over: true }),
  }) as RunWithAttribution;

const handoff = (slug: string, minute: number, state: RunState = 'completed'): RunHandoff => ({
  run_id: `${slug}-${minute}`,
  agent_slug: slug,
  agent_name: slug,
  state,
  created_at: at(minute),
});

describe('handoffsOf', () => {
  it('adds the runs that started since the page was read', () => {
    const desk = { ...run('desk', 0, false), handed_to: [handoff('spec', 1)] };
    const names = handoffsOf(desk, [run('check', 2), desk]).map((h) => h.run_id);
    expect(names).toEqual(['spec-1', 'check']);
  });

  it('stops at the next run that a person started', () => {
    const desk = run('desk', 0, false);
    const known = [run('late', 4), run('asked', 3, false), run('spec', 1), desk];
    expect(handoffsOf(desk, known).map((h) => h.run_id)).toEqual(['spec']);
  });

  it('leaves out the run that the same event started', () => {
    const byEvent = (r: RunWithAttribution) => ({
      ...r,
      started_by: { trigger_id: 't', delivery_id: 'd1' },
    });
    const verify = byEvent(run('verify', 1));
    const known = [run('qa', 2), byEvent(run('risk', 1)), verify];
    expect(handoffsOf(verify, known).map((h) => h.run_id)).toEqual(['qa']);
  });

  it('leaves out other chains and a run in none', () => {
    const desk = run('desk', 0, false);
    expect(handoffsOf(desk, [run('other', 1, true, 'c2')])).toEqual([]);
    const alone = { ...desk, link_chain_id: undefined };
    expect(handoffsOf(alone, [{ ...run('x', 1), link_chain_id: undefined }])).toEqual([]);
  });
});

it('keeps the handoffs of a run when the stream sends it without them', () => {
  const known = { ...run('desk', 0, false), handed_to: [handoff('spec', 1)] };
  expect(keepHandoffs(run('desk', 0, false), known).handed_to).toEqual(known.handed_to);
});

it('names an agent once when its runs follow each other, with its last run', () => {
  const trail = trailOf([
    handoff('spec', 1),
    handoff('check', 2),
    handoff('check', 3, 'active'),
    handoff('spec', 4),
  ]);
  expect(trail.map((s) => [s.name, s.runId, s.working])).toEqual([
    ['spec', 'spec-1', false],
    ['check', 'check-3', true],
    ['spec', 'spec-4', false],
  ]);
});
