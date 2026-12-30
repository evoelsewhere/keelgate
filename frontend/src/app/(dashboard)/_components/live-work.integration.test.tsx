/**
 * Tests for what the shell knows of the agents' work: how it is read and read again, and the figure
 * in the top bar with its list.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { Text } from '@keelgate/hades';
import type { WaitingOwner } from '@keelgate/shared/api';
import { renderWithProviders, server } from '@keelgate/test-utils';
import { MOCK_RUN_STATS } from '@keelgate/storybook/dashboard-frame';
import { LiveWorkProvider, StaticLiveWorkProvider, useLiveWork } from './live-work';
import { WAITING_OWNERS, waitingOf } from '../memory/_components/memory-mock-data';
import { NeedYou } from './need-you';
import {
  StaticWaitingProposalsProvider,
  WaitingProposalsProvider,
  useWaitingProposals,
} from './waiting-proposals';
import { minutesAgo, openRun } from './shell-test-support';

function Said() {
  return <Text>{JSON.stringify(useLiveWork())}</Text>;
}
const said = () => JSON.parse(screen.getByText(/counts/).textContent!) as Record<string, unknown>;
const renderWork = () =>
  renderWithProviders(
    <LiveWorkProvider>
      <Said />
    </LiveWorkProvider>,
  );

describe('LiveWorkProvider', () => {
  afterEach(() => vi.useRealTimers());

  it('reads the figures of the last day and the open runs', async () => {
    const asked: string[] = [];
    server.use(
      http.get('/api/agents/runs/stats', ({ request }) => {
        asked.push(new URL(request.url).search);
        return HttpResponse.json({ data: MOCK_RUN_STATS });
      }),
      http.get('/api/agents/runs', ({ request }) => {
        asked.push(new URL(request.url).searchParams.get('state')!);
        return HttpResponse.json({ data: [openRun('r-1', 'active')], next_cursor: null });
      }),
    );
    renderWork();
    await waitFor(() => expect(said().runs).toHaveLength(1));
    expect(said().counts).toEqual({ running: 3, waiting: 1, failed: 2 });
    expect(asked.sort()).toEqual(['?period=24h', 'idle,pending,starting,active,completing']);
  });

  it('knows nothing after a read that failed, and keeps what it knew after a later one', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    let answers = 0;
    let works = false;
    server.use(
      http.get('/api/agents/runs/stats', () => {
        answers += 1;
        return works
          ? HttpResponse.json({ data: MOCK_RUN_STATS })
          : HttpResponse.json({ code: 'unavailable' }, { status: 502 });
      }),
      http.get('/api/agents/runs', () => HttpResponse.error()),
    );
    renderWork();
    await waitFor(() => expect(answers).toBe(1));
    expect(said()).toEqual({ counts: null, runs: null });

    works = true;
    await act(() => vi.advanceTimersByTimeAsync(30_000));
    await waitFor(() => expect(said().counts).not.toBeNull());

    works = false;
    await act(() => vi.advanceTimersByTimeAsync(30_000));
    await waitFor(() => expect(answers).toBe(3));
    expect(said().counts).toEqual({ running: 3, waiting: 1, failed: 2 });
  });
});

describe('WaitingProposalsProvider', () => {
  afterEach(() => vi.useRealTimers());

  it('reads again every half minute, and keeps what it knew after a read that failed', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    let answers = 0;
    server.use(
      http.get('/api/agents/memories/waiting', () => {
        answers += 1;
        return answers === 1
          ? HttpResponse.json(waitingOf(WAITING_OWNERS))
          : HttpResponse.json({ message: 'down' }, { status: 502 });
      }),
    );
    function ToDecide() {
      const { data, error } = useWaitingProposals();
      return <Text>{`${data?.to_decide} ${error}`}</Text>;
    }
    renderWithProviders(
      <WaitingProposalsProvider>
        <ToDecide />
      </WaitingProposalsProvider>,
    );
    expect(await screen.findByText('6 null')).toBeInTheDocument();
    await act(() => vi.advanceTimersByTimeAsync(30_000));
    expect(await screen.findByText('6 down')).toBeInTheDocument();
    expect(answers).toBe(2);
  });
});

describe('NeedYou', () => {
  const renderNeed = (waiting: number, failed: number, owners: WaitingOwner[] = []) =>
    renderWithProviders(
      <StaticLiveWorkProvider work={{ counts: { running: 5, waiting, failed } }}>
        <StaticWaitingProposalsProvider waiting={{ data: waitingOf(owners) }}>
          <NeedYou />
        </StaticWaitingProposalsProvider>
      </StaticLiveWorkProvider>,
    );

  beforeEach(() => {
    server.use(
      http.get('/api/agents/runs', ({ request }) => {
        const state = new URL(request.url).searchParams.get('state');
        const data =
          state === 'idle'
            ? [openRun('w-1', 'idle')]
            : [
                openRun('f-1', 'failed', { completed_at: minutesAgo(60) }),
                openRun('f-old', 'failed', { completed_at: minutesAgo(60 * 25) }),
              ];
        return HttpResponse.json({ data, next_cursor: null });
      }),
    );
  });

  it('shows nothing when no run needs a person, though some run', () => {
    renderNeed(0, 0);
    expect(screen.queryByRole('button')).toBeNull();
  });

  it('counts both kinds and says each to a screen reader', () => {
    renderNeed(1, 2);
    expect(
      screen.getByRole('button', {
        name: '1 run waits for a reply, 2 runs failed in the last 24 hours',
      }),
    ).toHaveTextContent('3 need you');
  });

  it('counts the proposals that the reader may decide on, and no others', async () => {
    renderNeed(1, 0, WAITING_OWNERS);
    const button = screen.getByRole('button', {
      name: '1 run waits for a reply, 6 memory proposals to decide',
    });
    expect(button).toHaveTextContent('7 need you');
    await userEvent.click(button);
    expect(await screen.findByRole('link', { name: /Task w-1/ })).toBeInTheDocument();
    const line = screen.getByRole('link', { name: /^6 memory proposals to decide/ });
    expect(line).toHaveAttribute('href', '/memory');
    expect(line).toHaveTextContent('For 1 agent and 2 repositories');
  });

  it('shows nothing for proposals that somebody else decides on', () => {
    renderNeed(
      0,
      0,
      WAITING_OWNERS.map((o) => ({ ...o, can_decide: false })),
    );
    expect(screen.queryByRole('button')).toBeNull();
  });

  it('leads to the one agent whose proposals wait, and reads no runs for it', async () => {
    const asked = vi.fn();
    server.use(
      http.get('/api/agents/runs', () => {
        asked();
        return HttpResponse.json({ data: [], next_cursor: null });
      }),
    );
    renderNeed(0, 0, WAITING_OWNERS.slice(1, 3));
    await userEvent.click(screen.getByRole('button', { name: /^3 memory proposals to decide/ }));
    const line = await screen.findByRole('link', { name: /For Code Reviewer/ });
    expect(line).toHaveAttribute('href', '/agents/code-reviewer?tab=memory');
    expect(screen.queryByText('Nothing needs you.')).toBeNull();
    expect(asked).not.toHaveBeenCalled();
  });

  it('opens the runs that wait and those that failed in the last day', async () => {
    const user = userEvent.setup();
    renderNeed(1, 1);
    await user.click(screen.getByRole('button'));
    expect(await screen.findByRole('link', { name: /Task w-1/ })).toHaveAttribute(
      'href',
      '/agents/builder/runs/w-1',
    );
    expect(screen.getByRole('link', { name: /Task f-1/ })).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: /Task f-old/ })).toBeNull();
    expect(screen.getByRole('link', { name: 'All failed' })).toHaveAttribute(
      'href',
      '/runs?quick=failed',
    );
  });

  it('says so when the list does not load, and still leads to the runs', async () => {
    server.use(http.get('/api/agents/runs', () => HttpResponse.error()));
    const user = userEvent.setup();
    renderNeed(2, 0);
    await user.click(screen.getByRole('button'));
    expect(await screen.findByRole('alert')).toHaveTextContent('The runs did not load');
    expect(screen.getByRole('link', { name: 'All waiting' })).toBeInTheDocument();
  });
});
