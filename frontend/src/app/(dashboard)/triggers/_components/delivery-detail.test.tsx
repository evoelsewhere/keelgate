import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';

import { DeliveryDetail, deliveryOutcome } from './delivery-detail';
import type { DeliveryRow } from '../_types';
import { makeDelivery } from '../_types/fixtures';

/** The detail tests want a delivery that carried a payload and started a run. */
function delivery(overrides: Partial<DeliveryRow> = {}): DeliveryRow {
  return makeDelivery({
    id: 'd-1',
    triggerId: 't1',
    payloadExcerpt: '{"ref":"refs/heads/main"}',
    payloadBytes: 512,
    receivedAt: '2026-07-28T09:00:00Z',
    runs: [
      {
        triggerId: 't1',
        triggerName: 'gh-push',
        runId: 'run-9',
        status: 'dispatched',
        error: null,
        createdAt: '2026-07-28T09:00:01Z',
      },
    ],
    ...overrides,
  });
}

/** A delivery whose outcome a replay could actually recover. */
function failedDelivery(): DeliveryRow {
  return delivery({
    status: 'failed',
    runs: [
      {
        triggerId: 't1',
        triggerName: 'gh-push',
        runId: null,
        status: 'failed',
        error: 'agent type not found',
        createdAt: null,
      },
    ],
  });
}

describe('a delivery whose alert was over', () => {
  it('is no failure, says why, and is not offered again', () => {
    const error = 'the alert is over, and no run of it is open';
    const over = delivery({
      status: 'skipped',
      runs: [
        {
          triggerId: 't1',
          triggerName: 'gh-push',
          runId: null,
          status: 'alert_over',
          error,
          createdAt: null,
        },
      ],
    });
    expect(deliveryOutcome(over, 't1')).toMatchObject({
      error: null,
      note: error,
      redeliverable: false,
    });
  });
});

describe('a delivery the ticket limit held back', () => {
  const error =
    'start run: ticket limit reached: the runs of this ticket have reached its limit of $20.00';
  const held = delivery({
    status: 'skipped',
    error,
    runs: [
      {
        triggerId: 't1',
        triggerName: 'gh-push',
        runId: null,
        status: 'over_limit',
        error,
        createdAt: null,
      },
    ],
  });

  it('is no failure, says why, and can be delivered again', () => {
    for (const scope of [undefined, 't1']) {
      expect(deliveryOutcome(held, scope)).toMatchObject({
        error: null,
        note: 'The runs of this ticket have reached its limit of $20.00',
        redeliverable: true,
      });
    }
  });

  it('says that a lost run was not started again', () => {
    const lost = {
      ...held,
      status: 'dispatched',
      runs: [{ ...held.runs[0]!, runId: 'r', status: 'dispatched', error: null }, held.runs[0]!],
    };
    expect(deliveryOutcome(lost, 't1')).toMatchObject({
      runId: 'r',
      error: null,
      note: 'The lost run was not started again: the runs of this ticket have reached its limit of $20.00',
      redeliverable: false,
    });
  });

  it('offers no replay for a trigger that started its run', () => {
    const both = {
      ...held,
      status: 'dispatched',
      runs: [...held.runs, { ...held.runs[0]!, triggerId: 't2', runId: 'r', status: 'dispatched' }],
    };
    expect(deliveryOutcome(both).redeliverable).toBe(false);
    expect(deliveryOutcome(both, 't2').redeliverable).toBe(false);
    expect(deliveryOutcome(both, 't1').redeliverable).toBe(true);
  });
});

describe('scoping', () => {
  it('reads the outcome of the named trigger out of the fan-out', () => {
    render(
      <DeliveryDetail
        delivery={delivery({
          runs: [
            {
              triggerId: 't1',
              triggerName: null,
              runId: 'run-mine',
              status: 'dispatched',
              error: null,
              createdAt: null,
            },
            {
              triggerId: 't2',
              triggerName: 'theirs',
              runId: 'run-theirs',
              status: 'failed',
              error: 'boom',
              createdAt: null,
            },
          ],
        })}
        triggerId="t1"
      />,
    );
    expect(screen.getByText('run-mine')).toBeTruthy();
    expect(screen.queryByText('boom')).toBeNull();
  });

  it('falls back to the delivery-level verdict when no trigger is named', () => {
    render(<DeliveryDetail delivery={delivery({ runId: 'run-top', error: 'top level' })} />);
    expect(screen.getByText('run-top')).toBeTruthy();
    expect(screen.getByText('top level')).toBeTruthy();
  });
});

describe('a run the platform cut off', () => {
  const first = {
    triggerId: 't1',
    triggerName: 'gh-push',
    runId: 'run-9',
    status: 'dispatched' as const,
    error: null,
    createdAt: '2026-07-28T09:00:01Z',
  };

  it('links the first run and the one that ran it again', () => {
    const runs = [first, { ...first, runId: 'run-10' }];
    render(
      <DeliveryDetail
        delivery={delivery({ runs })}
        triggerId="t1"
        runHref={(id) => `/runs/${id}`}
      />,
    );
    expect(screen.getByRole('link', { name: 'run-9' })).toHaveAttribute('href', '/runs/run-9');
    expect(screen.getByRole('link', { name: 'run-10' })).toHaveAttribute('href', '/runs/run-10');
  });

  it('says why no second run started', () => {
    const why = 'the run was lost and not started again: a newer fire of the trigger waits';
    const runs = [first, { ...first, runId: null, status: 'superseded' as const, error: why }];
    render(<DeliveryDetail delivery={delivery({ runs })} triggerId="t1" />);
    expect(screen.getByText('run-9')).toBeInTheDocument();
    expect(screen.getByText(why)).toBeInTheDocument();
  });
});

describe('payload', () => {
  it('pretty-prints a JSON excerpt', () => {
    render(<DeliveryDetail delivery={delivery()} triggerId="t1" />);
    expect(screen.getByText(/refs\/heads\/main/)).toBeTruthy();
  });

  it('says so when the payload was purged, rather than showing nothing', () => {
    render(
      <DeliveryDetail
        delivery={delivery({ payloadPurged: true, payloadExcerpt: null })}
        triggerId="t1"
      />,
    );
    expect(screen.getByText(/purged past this tenant/)).toBeTruthy();
  });
});

describe('redeliver', () => {
  it('is not offered to a caller that cannot replay', () => {
    render(<DeliveryDetail delivery={delivery()} triggerId="t1" />);
    expect(screen.queryByRole('button', { name: /Redeliver/ })).toBeNull();
  });

  it('names the new delivery on success, and will not fire twice', async () => {
    const onRedeliver = vi.fn().mockResolvedValue({ deliveryId: 'd-2', error: null });
    render(<DeliveryDetail delivery={failedDelivery()} triggerId="t1" onRedeliver={onRedeliver} />);

    fireEvent.click(screen.getByRole('button', { name: 'Redeliver' }));

    expect(await screen.findByText('d-2')).toBeTruthy();
    expect(screen.getByText('Replayed as a new delivery.')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Replayed' }).hasAttribute('disabled')).toBe(true);
  });

  it('surfaces the failure and leaves the button usable', async () => {
    const onRedeliver = vi
      .fn()
      .mockResolvedValue({ deliveryId: null, error: 'delivery is not redeliverable' });
    render(<DeliveryDetail delivery={failedDelivery()} triggerId="t1" onRedeliver={onRedeliver} />);

    fireEvent.click(screen.getByRole('button', { name: 'Redeliver' }));

    expect(await screen.findByText('delivery is not redeliverable')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Redeliver' }).hasAttribute('disabled')).toBe(false);
  });

  it('is offered even when nothing ran, which is when a replay matters most', () => {
    render(
      <DeliveryDetail
        delivery={delivery({ status: 'failed', runs: [], runId: null })}
        triggerId="t1"
        onRedeliver={vi.fn()}
      />,
    );
    expect(screen.getByText('No run started for this delivery.')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Redeliver' })).toBeTruthy();
  });
});

describe('redeliver is offered only where it recovers something', () => {
  function renderFor(status: string) {
    return render(
      <DeliveryDetail
        delivery={delivery({
          status,
          runs: [
            {
              triggerId: 't1',
              triggerName: 'gh-push',
              runId: null,
              status,
              error: null,
              createdAt: null,
            },
          ],
        })}
        triggerId="t1"
        onRedeliver={vi.fn()}
      />,
    );
  }

  it.each(['failed', 'denied', 'dropped'])('offers replay of a %s outcome', (status) => {
    const view = renderFor(status);
    expect(screen.getByRole('button', { name: 'Redeliver' })).toBeTruthy();
    view.unmount();
  });

  it.each(['dispatched', 'verified', 'skipped', 'missed'])(
    'hides replay of a %s outcome',
    (status) => {
      const view = renderFor(status);
      expect(screen.queryByRole('button', { name: 'Redeliver' })).toBeNull();
      view.unmount();
    },
  );

  // A repeat that kept the event it swallowed, with whatever the row holds.
  function repeatDelivery(overrides: Partial<DeliveryRow> = {}): DeliveryRow {
    return delivery({
      status: 'duplicate',
      runId: null,
      reason: 'the event id in field "id" was already used here for a different event',
      runs: [
        {
          triggerId: 't1',
          triggerName: 'gh-push',
          runId: null,
          status: 'skipped',
          error: null,
          createdAt: null,
        },
      ],
      ...overrides,
    });
  }

  it('offers replay of the repeat that kept the event it swallowed', () => {
    render(<DeliveryDetail delivery={repeatDelivery()} triggerId="t1" onRedeliver={vi.fn()} />);
    expect(screen.getByRole('button', { name: 'Redeliver' })).toBeTruthy();
  });

  it('hides replay of a plain redelivery, which kept no body', () => {
    render(
      <DeliveryDetail
        delivery={repeatDelivery({ payloadBytes: null, payloadExcerpt: null })}
        triggerId="t1"
        onRedeliver={vi.fn()}
      />,
    );
    expect(screen.queryByRole('button', { name: 'Redeliver' })).toBeNull();
  });

  it('hides replay of a repeat a trigger already ran', () => {
    const ran = repeatDelivery({
      runId: 'run-7',
      runs: [
        {
          triggerId: 't1',
          triggerName: 'gh-push',
          runId: 'run-7',
          status: 'dispatched',
          error: null,
          createdAt: null,
        },
      ],
    });
    render(<DeliveryDetail delivery={ran} triggerId="t1" onRedeliver={vi.fn()} />);
    expect(screen.queryByRole('button', { name: 'Redeliver' })).toBeNull();
  });

  it('reads the delivery status when no trigger is named', () => {
    render(
      <DeliveryDetail delivery={delivery({ status: 'failed', runs: [] })} onRedeliver={vi.fn()} />,
    );
    expect(screen.getByRole('button', { name: 'Redeliver' })).toBeTruthy();
  });

  it('judges each trigger in a fan-out on its own outcome', async () => {
    const fanned = delivery({
      status: 'dispatched',
      runs: [
        {
          triggerId: 't1',
          triggerName: 'ok',
          runId: 'r1',
          status: 'dispatched',
          error: null,
          createdAt: null,
        },
        {
          triggerId: 't2',
          triggerName: 'broken',
          runId: null,
          status: 'failed',
          error: 'boom',
          createdAt: null,
        },
      ],
    });

    const ok = render(<DeliveryDetail delivery={fanned} triggerId="t1" onRedeliver={vi.fn()} />);
    expect(screen.queryByRole('button', { name: 'Redeliver' })).toBeNull();
    ok.unmount();

    const onRedeliver = vi.fn().mockResolvedValue({ deliveryId: 'd-2', error: null });
    render(<DeliveryDetail delivery={fanned} triggerId="t2" onRedeliver={onRedeliver} />);
    fireEvent.click(screen.getByRole('button', { name: 'Redeliver' }));
    // t1 did its work, so only t2 gets the delivery again.
    expect(onRedeliver).toHaveBeenCalledWith(fanned, 't2');
    expect(await screen.findByText('d-2')).toBeTruthy();
  });
});

describe('why an arrival ended without dispatching', () => {
  it('shows the delivery-level reason when there is no error to show', () => {
    render(
      <DeliveryDetail
        delivery={delivery({
          status: 'duplicate',
          reason: 'already delivered under d-0',
          runs: [],
        })}
      />,
    );

    expect(screen.getByText('already delivered under d-0')).toBeTruthy();
  });

  it('prefers a real error over the reason, rather than showing both', () => {
    render(
      <DeliveryDetail
        delivery={delivery({
          status: 'failed',
          error: 'start run: boom',
          reason: 'a reason',
          runs: [],
        })}
      />,
    );

    expect(screen.getByText('start run: boom')).toBeTruthy();
    expect(screen.queryByText('a reason')).toBeNull();
  });

  // A fire refused before it ever fanned out carries its reason only on the
  // delivery. Scoping past that left the panel silent on exactly the rows
  // someone opens to ask why.
  it('falls back to the delivery error when this trigger has no fan-out row', () => {
    render(
      <DeliveryDetail
        delivery={delivery({ status: 'failed', error: 'task: required', runs: [] })}
        triggerId="t1"
      />,
    );

    expect(screen.getByText('task: required')).toBeTruthy();
  });
});

describe('coalescing', () => {
  it('shows the rendered key', () => {
    render(
      <DeliveryDetail
        delivery={delivery({
          coalesceKeys: [{ triggerId: 't1', key: 'acme/api#7', keyTooLong: false }],
        })}
      />,
    );
    expect(screen.getByText('acme/api#7')).toBeTruthy();
  });

  it('says so when the key was too long', () => {
    render(
      <DeliveryDetail
        delivery={delivery({ coalesceKeys: [{ triggerId: 't1', key: null, keyTooLong: true }] })}
      />,
    );
    expect(screen.getByText('Key too long, not coalesced')).toBeTruthy();
  });

  it('shows only the named trigger key when scoped', () => {
    render(
      <DeliveryDetail
        delivery={delivery({
          coalesceKeys: [
            { triggerId: 't1', key: 'mine', keyTooLong: false },
            { triggerId: 't2', key: 'theirs', keyTooLong: false },
          ],
        })}
        triggerId="t1"
      />,
    );
    expect(screen.getByText('mine')).toBeTruthy();
    expect(screen.queryByText('theirs')).toBeNull();
  });

  it('names the trigger on each key when several triggers coalesced', () => {
    const run = (triggerId: string, triggerName: string) => ({
      triggerId,
      triggerName,
      runId: null,
      status: 'dispatched',
      error: null,
      createdAt: null,
    });
    render(
      <DeliveryDetail
        delivery={delivery({
          runs: [run('t1', 'gh-push'), run('t2', 'gh-review')],
          coalesceKeys: [
            { triggerId: 't1', key: 'a', keyTooLong: false },
            { triggerId: 't2', key: 'b', keyTooLong: false },
          ],
        })}
      />,
    );
    expect(screen.getByText('Key (gh-push)')).toBeTruthy();
    expect(screen.getByText('Key (gh-review)')).toBeTruthy();
  });

  it('shows which delivery replaced a superseded run', () => {
    render(
      <DeliveryDetail
        delivery={delivery({
          status: 'superseded',
          runs: [
            {
              triggerId: 't1',
              triggerName: 'gh-push',
              runId: null,
              status: 'superseded',
              error: null,
              supersededBy: 'd-newer',
              createdAt: null,
            },
          ],
        })}
      />,
    );
    expect(screen.getByText('Replaced by')).toBeTruthy();
    expect(screen.getByText('d-newer')).toBeTruthy();
  });

  it('shows nothing extra for an ordinary delivery', () => {
    render(<DeliveryDetail delivery={delivery()} />);
    expect(screen.queryByText('Coalescing')).toBeNull();
    expect(screen.queryByText('Replaced by')).toBeNull();
  });
});

describe('deliveryOutcome', () => {
  it('reads the named trigger out of the fan-out, and the delivery when none is named', () => {
    const d = failedDelivery();
    expect(deliveryOutcome(d, 't1')).toMatchObject({
      error: 'agent type not found',
      runId: null,
      redeliverable: true,
    });
    expect(deliveryOutcome(d).runId).toBe(d.runId);
  });

  it('reports a routed trigger that started nothing as a note, not a failure', () => {
    const d = delivery({
      reason: null,
      runs: [
        {
          triggerId: 't1',
          triggerName: 'gh-push',
          runId: null,
          status: 'unrouted',
          error: 'no agent fit',
          createdAt: null,
        },
      ],
    });
    expect(deliveryOutcome(d, 't1')).toMatchObject({ error: null, note: 'no agent fit' });
  });

  it('reads the delivery error when the named trigger has no fan-out row', () => {
    const d = delivery({ error: 'refused before fan-out', runs: [] });
    expect(deliveryOutcome(d, 't-missing')).toMatchObject({
      error: 'refused before fan-out',
      runId: null,
    });
  });

  it('judges an unscoped delivery by its own status and reason, not a fan-out row', () => {
    // A plain redelivery: it repeated what was already stored, so it kept no body.
    const d = delivery({
      status: 'duplicate',
      reason: 'seen before',
      payloadBytes: null,
      payloadExcerpt: null,
      runs: [
        {
          triggerId: 't1',
          triggerName: 'gh-push',
          runId: null,
          status: 'unrouted',
          error: 'no agent fit',
          createdAt: null,
        },
      ],
    });
    expect(deliveryOutcome(d)).toMatchObject({
      error: null,
      note: 'seen before',
      redeliverable: false,
    });
  });
});
