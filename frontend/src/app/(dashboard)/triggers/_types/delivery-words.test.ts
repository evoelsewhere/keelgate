import { describe, expect, it } from 'vitest';

import { makeDelivery } from './fixtures';
import { deliveryResult, deliverySourceTitle, deliveryStatusLabel } from './delivery-words';

const run = (status: string, runId: string | null = null) => ({
  triggerId: 't1',
  triggerName: 'gh-push',
  runId,
  status,
  error: null,
  createdAt: null,
});

describe('deliveryStatusLabel', () => {
  it('says "Started" for dispatched, and writes the others in sentence case', () => {
    expect(deliveryStatusLabel('dispatched')).toBe('Started');
    expect(deliveryStatusLabel('failed')).toBe('Failed');
    expect(deliveryStatusLabel('duplicate')).toBe('Duplicate');
    expect(deliveryStatusLabel('over_limit')).toBe('Over limit');
  });
});

describe('deliveryResult', () => {
  const result = (overrides: Parameters<typeof makeDelivery>[0]) =>
    deliveryResult(makeDelivery(overrides));

  it('says which limit held it back, with what a person can do for the tooltip', () => {
    const error = 'start run: ticket limit reached: its limit of $20.00';
    const held = { text: 'Ticket limit reached', title: 'its limit of $20.00' };
    expect(result({ status: 'skipped', error, runs: [run('over_limit')] })).toEqual(held);
    expect(result({ status: 'over_limit', error, runs: [] })).toEqual(held);
    const factory =
      'start run: factory limit reached: the runs of this factory have reached $50.00';
    expect(result({ status: 'over_limit', error: factory, runs: [] })).toEqual({
      text: 'Factory limit reached',
      title: 'the runs of this factory have reached $50.00',
    });
    expect(result({ status: 'over_limit', runs: [] })).toEqual({ text: 'Over a limit' });
    // Another agent of the trigger was started.
    expect(result({ runId: 'run_1', runs: [run('over_limit')] }).runId).toBe('run_1');
  });

  it('names the run, or counts several', () => {
    expect(result({ runId: 'run_3f61' })).toEqual({ text: 'run_3f61', runId: 'run_3f61' });
    expect(result({ runs: [run('dispatched'), run('dispatched')] }).text).toBe('2 runs');
  });

  it('gives the reason in words, with the whole chain for the tooltip', () => {
    const error = 'start run: status 500: {"message":"failed to start run"}';
    expect(result({ status: 'failed', error })).toEqual({
      text: 'Failed to start run',
      title: error,
    });
    expect(result({ status: 'missed', reason: 'platform was not running' }).text).toBe(
      'Platform was not running',
    );
  });

  it('says why nothing started, never the raw payload', () => {
    const payload = '{"action":"opened"}';
    expect(result({ status: 'skipped', payloadExcerpt: payload }).text).toBe(
      'No trigger was listening',
    );
    expect(result({ status: 'skipped', runs: [run('filtered')] }).text).toBe('Filtered out');
    expect(result({ status: 'skipped', runs: [run('paused')] }).text).toBe(
      'The trigger was paused',
    );
    expect(result({ status: 'skipped', runs: [run('unrouted')] }).text).toBe('No agent was chosen');
    expect(result({ status: 'skipped', runs: [run('alert_over')] }).text).toBe(
      'The alert was over',
    );
    const noWork = { ...run('unrouted'), routing: { outcome: 'no_work' } as never };
    expect(result({ status: 'skipped', runs: [noWork] }).text).toBe('No work asked for');
    expect(result({ status: 'verified' }).text).toBe('Waiting to be matched');
    expect(result({ status: 'failed' }).text).toBe('No run started');
  });
});

describe('deliverySourceTitle', () => {
  const sourceName = () => 'github-example-org';

  it('says what arrived from where', () => {
    expect(deliverySourceTitle(makeDelivery({ eventType: 'pull_request' }), sourceName)).toBe(
      'pull_request from github-example-org',
    );
  });

  it('names the trigger where there is no source', () => {
    const scheduled = makeDelivery({ kind: 'scheduled', sourceId: '', eventType: '' });
    expect(deliverySourceTitle(scheduled, sourceName)).toBe('gh-push, schedule');
    const manual = makeDelivery({ kind: 'manual', sourceId: '', eventType: '' });
    expect(deliverySourceTitle(manual, sourceName)).toBe('gh-push, manual fire');
  });

  it('keeps to the event where the source is not known', () => {
    expect(deliverySourceTitle(makeDelivery({ eventType: 'push' }))).toBe('push');
  });
});

describe('messages', () => {
  const row = (status: string, runs: string[]) =>
    ({
      status,
      runId: null,
      error: null,
      reason: null,
      runs: runs.map((s) => ({ status: s })),
    }) as never;

  it('says that a message went out, or why it was left out', () => {
    expect(deliveryResult(row('dispatched', ['sent'])).text).toBe('Message sent');
    expect(deliveryResult(row('dispatched', ['sent', 'sent'])).text).toBe('2 messages sent');
    expect(deliveryResult(row('skipped', ['repeated'])).text).toBe('Already said within the hour');
  });
});

describe('a schedule that checks first', () => {
  it('names no run when there was no work: that run is deleted', () => {
    const checked = makeDelivery({ status: 'skipped', runId: null, runs: [run('no_work', 'r-1')] });
    expect(deliveryResult(checked)).toEqual({ text: 'Checked, no work' });
    expect(deliveryStatusLabel('no_work')).toBe('No work');
  });
});
