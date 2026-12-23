/** Every chart of the usage pages draws each day of the period, also one without requests. */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from '@testing-library/react';
import { PreferencesProvider } from '../../../_preferences/preferences-context';
import { PREFERENCE_DEFAULTS } from '../../../_preferences/preferences.schema';
import { AnalyticsDashboard } from './analytics-dashboard';
import { analyticsResponse } from '../gateway-mock-data';
import { stubViewport } from './viewport-stub';

vi.mock('./analytics-line-chart', () => ({
  AnalyticsLineChart: ({ title, data }: { title: string; data: unknown[] }) => (
    <pre data-title={title}>{JSON.stringify(data)}</pre>
  ),
}));

beforeEach(() => {
  stubViewport(true);
  vi.useFakeTimers();
  // A Monday.
  vi.setSystemTime(new Date('2026-12-21T12:00:00Z'));
});
afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

const drawn = (title: string) =>
  JSON.parse(document.querySelector(`pre[data-title="${title}"]`)!.textContent!) as {
    period: string;
    [key: string]: unknown;
  }[];

describe('the usage charts over a quiet weekend', () => {
  it('draw the two empty days, at zero and with no response time', () => {
    const base = analyticsResponse('tenant', 7, 100);
    const day = base.buckets[0]!;
    const data = {
      ...base,
      buckets: ['2026-12-18', '2026-12-21'].map((date) => ({ ...day, date })),
      tokens_by_model: ['2026-12-18', '2026-12-21'].map((date) => ({
        date,
        model_id: 'm',
        total_tokens: 5,
      })),
    };
    render(
      <PreferencesProvider initialPreferences={PREFERENCE_DEFAULTS}>
        <AnalyticsDashboard
          data={data}
          status="success"
          error={null}
          days={7}
          granularity="daily"
          periodPrefKey="analytics.defaultPeriod"
          onSetDays={vi.fn()}
          onSetGranularity={vi.fn()}
        />
      </PreferencesProvider>,
    );

    const days = [14, 15, 16, 17, 18, 19, 20, 21].map((d) => `2026-12-${d}`);
    for (const title of [
      'Spend per day',
      'Tokens per day',
      'Requests per day',
      'Failed requests per day',
      'Response time',
      'Tokens by model',
    ]) {
      expect(drawn(title).map((row) => row.period)).toEqual(days);
    }
    expect(drawn('Requests per day')[5]).toMatchObject({ period: '2026-12-19', value: 0 });
    expect(drawn('Response time')[5]).toMatchObject({ p50: null, p95: null, p99: null });
    expect(drawn('Tokens by model')[5]).toMatchObject({ m: 0 });
  });
});
