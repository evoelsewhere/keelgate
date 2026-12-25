/**
 * Integration tests for the request log: the table from 1100 px, rows below it, and the dialog both
 * open.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import { PreferencesProvider } from '../../_preferences/preferences-context';
import { PREFERENCE_DEFAULTS } from '../../_preferences/preferences.schema';
import { LogsProvider } from '../_context/logs-context';
import { LogsTab } from './logs-tab';
import { FAILED_LOG_RECORD, KEY_IDS, LOG_AGENTS, LOG_RECORDS, PATS } from './gateway-mock-data';
import { stubViewport } from './set-viewport';
import type { UsageScope } from '../_types';

vi.mock('next/navigation', () => ({
  useSearchParams: () => new URLSearchParams(),
}));

interface Over {
  error?: string | null;
  records?: typeof LOG_RECORDS;
  selectedKeyId?: string;
  scope?: UsageScope;
  columns?: Record<string, boolean>;
}

function renderTab(over: Over = {}) {
  return renderWithProviders(
    <PreferencesProvider
      initialPreferences={{
        ...PREFERENCE_DEFAULTS,
        tables: {
          ...PREFERENCE_DEFAULTS.tables,
          columns: over.columns ? { inferenceLogs: over.columns } : {},
        },
      }}
    >
      <LogsProvider
        initialRecords={over.records ?? LOG_RECORDS}
        initialHasNextPage={false}
        initialNextCursor={null}
        initialPats={PATS}
        initialError={over.error ?? null}
        initialScope={over.scope ?? 'personal'}
      >
        <LogsTab selectedKeyId={over.selectedKeyId} agents={LOG_AGENTS} />
      </LogsProvider>
    </PreferencesProvider>,
  );
}

const headers = () => screen.getAllByRole('columnheader').map((h) => h.textContent?.trim());
const openFailed = () =>
  userEvent.click(screen.getByLabelText(`View request ${FAILED_LOG_RECORD.id}`));

afterEach(() => vi.restoreAllMocks());

describe('the log table', () => {
  beforeEach(() => stubViewport(true));

  it('shows seven columns and leaves the rest to the columns menu', () => {
    renderTab();
    expect(headers().filter(Boolean)).toEqual([
      'Time',
      'Result',
      'Model',
      'Key',
      'Tokens',
      'Latency',
      'Cost',
    ]);
    expect(screen.queryByText(FAILED_LOG_RECORD.id)).not.toBeInTheDocument();
  });

  it('shows the columns the person turned on before', () => {
    renderTab({ columns: { providerModel: true, requestId: true } });
    expect(headers()).toEqual(expect.arrayContaining(['Provider model', 'Request id']));
    expect(screen.getByText(FAILED_LOG_RECORD.id)).toBeInTheDocument();
  });

  it('writes the result in words and counts each side of the filter', async () => {
    const user = userEvent.setup();
    renderTab();
    const failed = LOG_RECORDS.filter((r) => r.status !== 'success');
    expect(screen.getAllByText('Succeeded').length).toBeGreaterThan(0);
    await user.click(screen.getByRole('button', { name: /^Failed/ }));
    expect(screen.getAllByRole('row')).toHaveLength(failed.length + 1);
  });

  it('finds a request by its id although the column is off', async () => {
    const user = userEvent.setup();
    renderTab();
    await user.type(
      screen.getByRole('textbox', { name: /Search request id/ }),
      FAILED_LOG_RECORD.id,
    );
    expect(screen.getAllByRole('row')).toHaveLength(2);
  });

  it('shows the key it is filtered to and offers to clear it', () => {
    renderTab({ selectedKeyId: KEY_IDS.codeReviewer });
    expect(screen.getByRole('combobox', { name: 'Filter logs by API key' })).toHaveValue(
      KEY_IDS.codeReviewer,
    );
    expect(screen.getByRole('button', { name: 'Clear filters' })).toBeInTheDocument();
  });

  it('has Refresh as an icon with a name', () => {
    renderTab();
    expect(screen.getByRole('button', { name: 'Refresh' })).toHaveTextContent('');
  });
});

describe('whose requests they are', () => {
  beforeEach(() => stubViewport(true));

  it('says that they are the person’s own, without an agent column or filter', () => {
    renderTab();
    expect(screen.getByText(/^Your own requests through the gateway/)).toBeInTheDocument();
    expect(headers()).not.toContain('Agent');
    expect(screen.queryByRole('combobox', { name: 'Filter logs by agent' })).toBeNull();
  });

  it('names the agent of each request of the tenant and asks the gateway for one agent’s', async () => {
    const user = userEvent.setup();
    const asked: string[] = [];
    server.use(
      http.get('/api/usage', ({ request }) => {
        asked.push(new URL(request.url).search);
        return HttpResponse.json({
          records: LOG_RECORDS.filter((r) => r.agent_slug === 'coder'),
          hasNextPage: false,
          nextCursor: null,
          scope: 'tenant',
          pats: PATS,
        });
      }),
    );
    renderTab({ scope: 'tenant' });
    expect(screen.getByText(/^Every request of the tenant/)).toBeInTheDocument();
    expect(headers()).toContain('Agent');
    expect(screen.getAllByRole('cell', { name: 'Code Reviewer' }).length).toBeGreaterThan(0);

    await user.selectOptions(
      screen.getByRole('combobox', { name: 'Filter logs by agent' }),
      'Coder',
    );
    const coder = LOG_RECORDS.filter((r) => r.agent_slug === 'coder').length;
    await waitFor(() => expect(screen.getAllByRole('row')).toHaveLength(coder + 1));
    expect(asked).toEqual(['?agent=coder']);
  });

  it('dates a request that is not from today', () => {
    const at = new Date(Date.now() - 48 * 3_600_000);
    renderTab({ records: [{ ...LOG_RECORDS[0]!, created_at: at.toISOString() }] });
    const day = at.toLocaleDateString('en-US', { month: 'short', day: 'numeric' });
    expect(within(screen.getAllByRole('row')[1]!).getByText(new RegExp(`^${day}`))).toBeVisible();
  });
});

describe('the request dialog', () => {
  beforeEach(() => stubViewport(true));

  it('is headed by the model and leads a failed request with what failed', async () => {
    renderTab();
    await openFailed();
    const dialog = await screen.findByRole('dialog');
    expect(
      within(dialog).getByRole('heading', { name: FAILED_LOG_RECORD.virtual_model_id! }),
    ).toBeInTheDocument();
    const alert = within(dialog).getByRole('alert');
    expect(alert).toHaveTextContent(FAILED_LOG_RECORD.error_code!);
    expect(alert).toHaveTextContent(FAILED_LOG_RECORD.failure_details!.provider_error_message!);
    const text = dialog.textContent!;
    expect(text.indexOf(FAILED_LOG_RECORD.error_code!)).toBeLessThan(text.indexOf('Request id'));
    for (const group of ['Request', 'Cost and tokens', 'Who and how']) {
      expect(within(dialog).getByText(group)).toBeInTheDocument();
    }
  });
});

describe('empty and failed', () => {
  beforeEach(() => stubViewport(true));

  it('says the logs did not load and offers to try again', () => {
    renderTab({ error: 'Failed to reach inference gateway', records: [] });
    expect(screen.getByRole('alert')).toHaveTextContent('Logs did not load');
    expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument();
  });

  it('keeps the rows and says so when a later load failed', () => {
    renderTab({ error: 'Failed to reach inference gateway' });
    expect(screen.getByRole('alert')).toHaveTextContent('Failed to reach inference gateway');
    expect(screen.getAllByRole('row').length).toBeGreaterThan(1);
  });

  it('points to Setup when nothing was ever sent', () => {
    renderTab({ records: [] });
    expect(screen.getByRole('link', { name: 'How to set up a tool' })).toHaveAttribute(
      'href',
      '/model-gateway/setup',
    );
  });
});

describe('on a phone', () => {
  beforeEach(() => stubViewport(false));

  it('lists each request by model, result and figures, and opens the same dialog', async () => {
    renderTab();
    expect(screen.queryByRole('table')).not.toBeInTheDocument();
    const rows = screen.getAllByRole('button', { name: /^View request / });
    expect(rows).toHaveLength(LOG_RECORDS.length);
    expect(rows[0]).toHaveTextContent(/tokens, [\d.]+m?s, /);
    await openFailed();
    expect(await screen.findByRole('dialog')).toBeInTheDocument();
  });

  it('filters by key with the same select', () => {
    renderTab();
    const select = screen.getByRole('combobox', { name: 'Filter logs by API key' });
    expect(within(select).getAllByRole('option')).toHaveLength(PATS.length + 1);
  });
});
