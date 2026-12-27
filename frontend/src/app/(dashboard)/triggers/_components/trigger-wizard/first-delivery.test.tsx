import { act, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const api = vi.hoisted(() => ({ getSource: vi.fn(), listDeliveryPage: vi.fn() }));
vi.mock('../../_services/triggers-api', () => api);

import { FirstDelivery } from './first-delivery';

const source = (over: object) => api.getSource.mockResolvedValue({ source: over, error: null });
const latest = (over: object) =>
  api.listDeliveryPage.mockResolvedValue({ deliveries: [over], nextCursor: null, error: null });
const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));

describe('FirstDelivery', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.clearAllMocks();
    source({ accepted_count: 0, rejection_count: 0 });
  });
  afterEach(() => vi.useRealTimers());

  it('waits, says why one was refused, and stops asking once one arrived', async () => {
    render(<FirstDelivery sourceId="src-1" sender="Datadog" />);
    await pass(0);
    expect(screen.getByText('Waiting for the first delivery from Datadog.')).toBeTruthy();

    source({ accepted_count: 0, rejection_count: 1, last_rejection_reason: 'invalid signature' });
    await pass(3_000);
    expect(screen.getByText(/A delivery was refused.*the secret is not/)).toBeTruthy();

    source({
      accepted_count: 0,
      rejection_count: 2,
      last_rejection_reason: 'the delivery has no field id',
    });
    await pass(3_000);
    expect(screen.getByText(/2 deliveries were refused.*has no field id/)).toBeTruthy();

    source({ accepted_count: 1, rejection_count: 2 });
    latest({ event_type: 'alert.firing' });
    await pass(3_000);
    expect(screen.getByText(/arrived: alert.firing/)).toBeTruthy();
    expect(api.listDeliveryPage).toHaveBeenCalledWith({ sourceId: 'src-1', limit: 1 });
    const asked = api.getSource.mock.calls.length;
    await pass(60_000);
    expect(api.getSource).toHaveBeenCalledTimes(asked);
  });

  it('says that a delivery holds nothing a trigger can read, and sees the corrected one', async () => {
    source({ accepted_count: 1 });
    latest({ event_type: '', reason: 'the payload is not an alert: it has no key' });
    render(<FirstDelivery sourceId="src-1" sender="Datadog" />);
    await pass(0);
    expect(screen.getByText(/no trigger can read it.*it has no key/)).toBeTruthy();
    latest({ event_type: 'alert.firing' });
    await pass(3_000);
    expect(screen.getByText(/The source works/)).toBeTruthy();
  });

  it('gives up after half an hour, and stops when it is closed', async () => {
    const { unmount } = render(<FirstDelivery sourceId="src-1" sender="Datadog" />);
    await pass(31 * 60_000);
    expect(screen.getByText(/Nothing arrived for half an hour/)).toBeTruthy();
    unmount();

    const second = render(<FirstDelivery sourceId="src-1" sender="Datadog" />);
    await pass(0);
    second.unmount();
    const asked = api.getSource.mock.calls.length;
    await pass(60_000);
    expect(api.getSource).toHaveBeenCalledTimes(asked);
  });
});
