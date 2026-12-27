/** Integration tests for Needs attention: how it says what it does not show, and where that is. */
import { describe, expect, it, vi } from 'vitest';
import { screen } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import type { RunWithAttribution } from '@keelgate/shared/api';
import { buildRuns } from '../../runs/_components/runs-mock-data';
import { ResourceProvider } from '../_hooks/use-resource';
import { AttentionWidget } from './run-widgets';

vi.mock('next/navigation', () => ({ useRouter: () => ({ push: vi.fn() }) }));

const HOUR = 3_600_000;
const [base] = buildRuns();
const runs = (state: RunWithAttribution['state'], n: number): RunWithAttribution[] =>
  Array.from({ length: n }, (_, i) => ({
    ...base!,
    id: `${state}-${i}`,
    state,
    completed_at: state === 'failed' ? new Date(Date.now() - HOUR).toISOString() : null,
  }));

/** Answers the first 20 runs of each state, as the widget asks for them. */
function show(waiting: number, failed: number) {
  const asked: URLSearchParams[] = [];
  server.use(
    http.get('/api/agents/runs', ({ request }) => {
      const { searchParams } = new URL(request.url);
      asked.push(searchParams);
      const all =
        searchParams.get('state') === 'idle' ? runs('idle', waiting) : runs('failed', failed);
      return HttpResponse.json({
        data: all.slice(0, 20),
        next_cursor: all.length > 20 ? 'next' : null,
      });
    }),
  );
  renderWithProviders(
    <ResourceProvider>
      <AttentionWidget period="7d" />
    </ResourceProvider>,
    { scopes: [] },
  );
  return asked;
}

describe('AttentionWidget', () => {
  it('gives the least there can be when more runs wait than it read, and leads to them', async () => {
    show(45, 0);
    expect(await screen.findByText('At least 13 more not shown')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'All waiting runs' })).toHaveAttribute(
      'href',
      '/runs?quick=waiting',
    );
    expect(screen.queryByRole('link', { name: 'All failed runs' })).toBeNull();
  });

  it('gives the number when it read them all, and leads to the failed runs of the last day', async () => {
    const asked = show(3, 6);
    expect(await screen.findByText('2 more not shown')).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'All waiting runs' })).toBeNull();
    const link = new URL(
      screen.getByRole('link', { name: 'All failed runs' }).getAttribute('href')!,
      'http://x',
    ).searchParams;
    const since = asked.find((q) => q.get('state') !== 'idle')!.get('ended_after');
    expect(link.get('quick')).toBe('failed');
    expect(link.get('ended_after')).toBe(since);
    const age = Date.now() - Date.parse(since!);
    expect(age).toBeGreaterThanOrEqual(24 * HOUR);
    expect(age).toBeLessThan(25 * HOUR);
  });
});
