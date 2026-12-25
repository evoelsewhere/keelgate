import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, render, screen } from '@testing-library/react';
import { StaticPermissionsProvider } from './permissions-provider';
import { runPauseChanged, RunPauseLine } from './run-pause-line';

const settle = (ms = 0) => act(() => vi.advanceTimersByTimeAsync(ms));
const line = () => screen.queryByRole('status');

describe('RunPauseLine', () => {
  const fetchMock = vi.fn();
  const answer = (over: object = {}) =>
    fetchMock.mockImplementation(async () =>
      Response.json({
        data: {
          paused: true,
          reason: 'Deployment of version 1.4',
          ends_at: new Date(Date.now() + 60_000).toISOString(),
          ...over,
        },
      }),
    );
  const show = (scopes: string[] = []) =>
    render(
      <StaticPermissionsProvider scopes={scopes}>
        <RunPauseLine />
      </StaticPermissionsProvider>,
    );

  beforeEach(() => {
    vi.useFakeTimers();
    fetchMock.mockReset();
    vi.stubGlobal('fetch', fetchMock);
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it('draws nothing while new runs are not paused', async () => {
    answer({ paused: false });
    show();
    await settle();
    expect(line()).toBeNull();
  });

  it('says why and until when, and asks for no count that the person may not have', async () => {
    answer();
    show();
    await settle();
    expect(line()).toHaveTextContent(/^New runs are paused until .*: Deployment of version 1\.4$/);
    expect(fetchMock).toHaveBeenCalledWith('/api/run-pause', { cache: 'no-store' });
  });

  it('counts the runs at work for who may read the platform settings', async () => {
    answer({ runs_at_work: 2 });
    show(['platform:settings:read']);
    await settle();
    expect(fetchMock).toHaveBeenCalledWith('/api/run-pause?at_work=1', { cache: 'no-store' });
    expect(line()).toHaveTextContent('Deployment of version 1.4. 2 runs are still at work.');
  });

  it('leaves the reason as it was written, and ends it with one period', async () => {
    answer({ reason: 'Moving v1..v2.', runs_at_work: 1 });
    show(['platform:settings:read']);
    await settle();
    expect(line()).toHaveTextContent(/: Moving v1\.\.v2\. 1 run is still at work\.$/);
  });

  it('goes at the end of the pause, also when the server is away', async () => {
    answer();
    show();
    await settle();
    fetchMock.mockRejectedValue(new Error('away'));
    await settle(45_000);
    expect(line()).not.toBeNull();
    await settle(20_000);
    expect(line()).toBeNull();
  });

  it('follows a change on this page at once', async () => {
    answer({ paused: false });
    show();
    await settle();
    answer();
    act(() => runPauseChanged());
    await settle();
    expect(line()).not.toBeNull();
  });
});
