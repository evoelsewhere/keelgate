/**
 * Integration tests for the inference logs page: the table from 768 px, cards below it, and the
 * detail dialog both open.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '@keelgate/test-utils';
import { LogsProvider } from '../_context/logs-context';
import { LogsTab } from './logs-tab';
import { FAILED_LOG_RECORD, LOG_RECORDS, PATS } from './gateway-mock-data';
import { stubViewport } from './set-viewport';

vi.mock('next/navigation', () => ({
  useSearchParams: () => new URLSearchParams(),
}));

function renderTab(over: { error?: string | null; records?: typeof LOG_RECORDS } = {}) {
  return renderWithProviders(
    <LogsProvider
      initialRecords={over.records ?? LOG_RECORDS}
      initialHasNextPage={false}
      initialNextCursor={null}
      initialPats={PATS}
      initialError={over.error ?? null}
    >
      <LogsTab />
    </LogsProvider>,
  );
}

afterEach(() => vi.restoreAllMocks());

describe('LogsTab on a wide screen', () => {
  beforeEach(() => stubViewport(true));

  it('headed by the page title with Refresh as its action', () => {
    renderTab();
    expect(screen.getByRole('heading', { level: 1, name: 'Inference logs' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Refresh/ })).toBeInTheDocument();
  });

  it('shows the requests in a table and opens one in the detail dialog', async () => {
    const user = userEvent.setup();
    renderTab();
    expect(screen.getByRole('table')).toBeInTheDocument();
    await user.click(screen.getByText(FAILED_LOG_RECORD.id));
    const dialog = await screen.findByRole('dialog');
    expect(within(dialog).getByText('Request detail')).toBeInTheDocument();
    expect(within(dialog).getByText('Outcome')).toBeInTheDocument();
  });

  it('reports a load error above the table', () => {
    renderTab({ error: 'Failed to reach inference gateway', records: [] });
    expect(screen.getByText('Failed to reach inference gateway')).toBeInTheDocument();
  });
});

describe('LogsTab on a phone', () => {
  beforeEach(() => stubViewport(false));

  it('shows each request as a card led by its model and outcome', () => {
    renderTab();
    expect(screen.queryByRole('table')).not.toBeInTheDocument();
    const cards = screen.getAllByRole('button', { name: /^View request / });
    expect(cards).toHaveLength(LOG_RECORDS.length);
    expect(within(cards[0]).getByText(/ms$/)).toBeInTheDocument();
  });

  it('opens the same detail dialog from a card', async () => {
    const user = userEvent.setup();
    renderTab();
    await user.click(screen.getByRole('button', { name: `View request ${FAILED_LOG_RECORD.id}` }));
    expect(await screen.findByRole('dialog')).toBeInTheDocument();
  });

  it('narrows to failed requests with the outcome control', async () => {
    const user = userEvent.setup();
    renderTab();
    await user.click(screen.getByRole('button', { name: /^Error/ }));
    const failed = LOG_RECORDS.filter((r) => r.status !== 'success');
    expect(screen.getAllByRole('button', { name: /^View request / })).toHaveLength(failed.length);
  });

  it('filters by API key with a select, as the table does from its Key column', () => {
    renderTab();
    const select = screen.getByRole('combobox', { name: 'Filter logs by API key' });
    const options = within(select).getAllByRole('option');
    expect(options[0]).toHaveTextContent('All keys');
    expect(options).toHaveLength(PATS.length + 1);
  });
});
