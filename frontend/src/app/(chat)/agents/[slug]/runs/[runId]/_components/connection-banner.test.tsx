import { act, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ConnectionBanner, RECONNECT_QUIET_MS } from './connection-banner';

let connectionStatus = 'open';
vi.mock('../_context/run-context', () => ({
  useRunContext: () => ({ connectionStatus, reconnect: vi.fn() }),
}));

describe('ConnectionBanner', () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  it('says nothing about a short reconnect, and waits again for the next one', () => {
    connectionStatus = 'reconnecting';
    const { rerender } = render(<ConnectionBanner />);
    act(() => vi.advanceTimersByTime(RECONNECT_QUIET_MS - 1));
    expect(screen.queryByRole('status')).toBeNull();

    connectionStatus = 'open';
    rerender(<ConnectionBanner />);
    connectionStatus = 'reconnecting';
    rerender(<ConnectionBanner />);
    act(() => vi.advanceTimersByTime(RECONNECT_QUIET_MS - 1));
    expect(screen.queryByRole('status')).toBeNull();
    act(() => vi.advanceTimersByTime(1));
    expect(screen.getByRole('status')).toHaveTextContent('Reconnecting');
  });

  it('reports a lost connection at once, with a way to reconnect', () => {
    connectionStatus = 'closed';
    render(<ConnectionBanner />);
    expect(screen.getByRole('button', { name: 'Reconnect' })).toBeInTheDocument();
  });
});
