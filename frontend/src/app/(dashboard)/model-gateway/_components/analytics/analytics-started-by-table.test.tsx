import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, render, screen } from '@testing-library/react';
import { AnalyticsStartedByTable, startedByName } from './analytics-started-by-table';
import { stubViewport } from './viewport-stub';

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const person = {
  user_id: 'usr_1',
  display_name: 'Maya Chen',
  run_count: 21,
  request_count: 655,
  total_tokens: 1_902_311,
  estimated_cost_usd: 23.4,
};

describe('AnalyticsStartedByTable', () => {
  it('says why the usage could not be read', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue({ ok: false, json: async () => ({ message: 'No access.' }) }),
    );
    render(<AnalyticsStartedByTable days={7} />);
    expect(await screen.findByText('No access.')).toBeInTheDocument();
  });

  it('keeps the newer period when the older answer arrives late', async () => {
    let finishOld: (body: unknown) => void = () => {};
    vi.stubGlobal(
      'fetch',
      vi
        .fn()
        .mockResolvedValueOnce({ ok: false, json: () => new Promise((r) => (finishOld = r)) })
        .mockResolvedValueOnce({ ok: true, json: async () => ({ data: { people: [person] } }) }),
    );
    const { rerender } = render(<AnalyticsStartedByTable days={7} />);
    rerender(<AnalyticsStartedByTable days={30} />);
    expect(await screen.findByText('Maya Chen')).toBeInTheDocument();

    await act(async () => finishOld({ message: 'Old failure.' }));
    expect(screen.getByText('Maya Chen')).toBeInTheDocument();
  });
});

describe('AnalyticsStartedByTable layouts', () => {
  const answer = () =>
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue({ ok: true, json: async () => ({ data: { people: [person] } }) }),
    );

  it('draws a table with a column per figure on a wide screen', async () => {
    stubViewport(true);
    answer();
    render(<AnalyticsStartedByTable days={7} />);
    expect(await screen.findByText('Maya Chen')).toBeInTheDocument();
    expect(screen.getByRole('table')).toBeInTheDocument();
  });

  it('draws one card per person on a phone, with the cost leading', async () => {
    stubViewport(false);
    answer();
    render(<AnalyticsStartedByTable days={7} />);
    expect(await screen.findByText('Maya Chen')).toBeInTheDocument();
    expect(screen.queryByRole('table')).not.toBeInTheDocument();
    expect(screen.getByText('$23.40')).toBeInTheDocument();
    expect(screen.getByText('655')).toBeInTheDocument();
  });

  it('says there is nothing to show for a quiet period', async () => {
    stubViewport(false);
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue({ ok: true, json: async () => ({ data: { people: [] } }) }),
    );
    render(<AnalyticsStartedByTable days={30} />);
    expect(
      await screen.findByText('No runs started through an integration in the last 30 days.'),
    ).toBeInTheDocument();
  });
});

describe('startedByName', () => {
  it('names a person the gateway sends with no name', () => {
    expect(startedByName({ ...person, display_name: '' })).toBe('usr_1');
    expect(startedByName(person)).toBe('Maya Chen');
  });
});
