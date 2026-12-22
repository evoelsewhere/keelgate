import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, within } from '@testing-library/react';
import { renderWithProviders } from '@keelgate/test-utils';
import { PreferencesProvider } from '../../../_preferences/preferences-context';
import { PREFERENCE_DEFAULTS } from '../../../_preferences/preferences.schema';
import { AnalyticsMeProvider } from '../../_context/analytics-context';
import { stubViewport } from '../../_components/set-viewport';
import {
  BUDGET_STATUS,
  BUDGET_STATUS_REACHED,
  analyticsResponse,
} from '../../_components/gateway-mock-data';
import type { BudgetStatus } from '../../_types';
import { MyUsageTab } from './my-usage-tab';

vi.setConfig({ testTimeout: 30_000 });

class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}

beforeEach(() => {
  vi.stubGlobal('ResizeObserver', ResizeObserverStub);
  stubViewport(true);
  vi.stubGlobal(
    'fetch',
    vi.fn(async () => new Response(JSON.stringify({ data: [{}, {}, {}], next_cursor: null }))),
  );
});
afterEach(() => vi.unstubAllGlobals());

function renderTab(budget: BudgetStatus | null) {
  return renderWithProviders(
    <PreferencesProvider initialPreferences={PREFERENCE_DEFAULTS}>
      <AnalyticsMeProvider initialData={analyticsResponse('personal', 30, 380)} initialError={null}>
        <MyUsageTab pats={[]} initialBudget={budget} />
      </AnalyticsMeProvider>
    </PreferencesProvider>,
  );
}

const strip = () => document.querySelector('[data-slot="metric-strip"]') as HTMLElement;

describe('MyUsageTab budget', () => {
  it('shows every limit with what is spent of it', () => {
    renderTab(BUDGET_STATUS);
    expect(screen.getByText('Monthly budget')).toBeInTheDocument();
    expect(screen.getByText('$286.40 of $400.00')).toBeInTheDocument();
    expect(screen.getByText('Team pool (engineering), weekly')).toBeInTheDocument();
    expect(screen.getByText('Near the limit')).toBeInTheDocument();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  });

  it('says first that requests are blocked, by which limit and until when', () => {
    renderTab(BUDGET_STATUS_REACHED);
    const notice = screen.getByRole('alert');
    expect(notice.textContent).toMatch(
      /^Requests are blocked until the (week|month) resets\. The .+ is used up\./,
    );
    expect(notice.compareDocumentPosition(strip()) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it('shows no budget section when no limit applies', () => {
    renderTab(null);
    expect(screen.queryByText('Budget')).not.toBeInTheDocument();
  });
});

describe('MyUsageTab figures', () => {
  it('counts the runs the person started, with a way to them, in place of latency', async () => {
    renderTab(null);
    expect(await within(strip()).findByText('3')).toBeInTheDocument();
    expect(within(strip()).getByText('Runs you started')).toBeInTheDocument();
    expect(within(strip()).getByRole('link', { name: 'Open runs' })).toHaveAttribute(
      'href',
      '/runs?mine=true',
    );
    expect(within(strip()).queryByText('Latency')).not.toBeInTheDocument();
  });
});
