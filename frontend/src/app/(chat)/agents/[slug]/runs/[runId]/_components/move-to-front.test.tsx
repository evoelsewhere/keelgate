import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { StaticPermissionsProvider } from '@keelgate/app/(dashboard)/_components/permissions-provider';
import type { QueuedRun } from '@keelgate/shared/api';
import { MoveToFront } from './move-to-front';

const wait = (over: Partial<QueuedRun> = {}): QueuedRun => ({
  run_id: 'run-1',
  agent: { id: 'a', slug: 'builder', name: 'Builder' },
  reason: 'memory',
  since: '2026-12-25T10:00:00Z',
  place: 3,
  ...over,
});

function show(over: Partial<QueuedRun> = {}, scopes = ['agents:runs:write']) {
  const onMoved = vi.fn();
  render(
    <StaticPermissionsProvider scopes={scopes}>
      <MoveToFront wait={wait(over)} onMoved={onMoved} />
    </StaticPermissionsProvider>,
  );
  return onMoved;
}
const button = () => screen.queryByRole('button', { name: 'Move to the front' });

describe('MoveToFront', () => {
  const fetchMock = vi.fn();
  beforeEach(() => {
    fetchMock.mockReset();
    vi.stubGlobal('fetch', fetchMock);
  });
  afterEach(() => vi.unstubAllGlobals());

  it('is there for who may stop every run, and only behind another run', () => {
    show();
    expect(button()).toBeVisible();
  });

  it.each([
    ['a person with the runs of one agent', {}, ['agents:runs:builder:write']],
    ['the first in line', { place: 1 }, ['agents:runs:write']],
    ['a wait without a line', { place: undefined }, ['agents:runs:write']],
  ])('is not there for %s', (_, over, scopes) => {
    show(over as Partial<QueuedRun>, scopes);
    expect(button()).toBeNull();
  });

  it('moves the run once, however often it is pressed, and reads the queue again', async () => {
    let answer = (_: Response) => {};
    fetchMock.mockReturnValue(new Promise<Response>((resolve) => (answer = resolve)));
    const onMoved = show();
    fireEvent.click(button()!);
    fireEvent.click(button()!);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(fetchMock).toHaveBeenCalledWith('/api/agents/runs/run-1/front', { method: 'POST' });
    answer(Response.json({ run: wait({ place: 1 }), moved: true }));
    await waitFor(() => expect(onMoved).toHaveBeenCalled());
    expect(screen.queryByRole('status')).toBeNull();
  });

  it('says why a run stays behind those that were passed often', async () => {
    fetchMock.mockResolvedValue(Response.json({ run: wait({ place: 2 }), moved: false }));
    show();
    fireEvent.click(button()!);
    expect(await screen.findByRole('status')).toHaveTextContent(
      'It stays where it is. The runs before it have been passed three times.',
    );
  });

  it('says why it could not move, and can be pressed again', async () => {
    fetchMock.mockResolvedValue(
      Response.json(
        { code: 'conflict', message: 'the run is not queued any more' },
        { status: 409 },
      ),
    );
    show();
    fireEvent.click(button()!);
    expect(await screen.findByRole('status')).toHaveTextContent('The run is not queued any more.');
    expect(button()).toBeEnabled();
  });
});
