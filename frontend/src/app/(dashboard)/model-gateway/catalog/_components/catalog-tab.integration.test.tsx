/** Integration tests for the catalog page: its primary action and its price sync line. */
import { describe, expect, it, vi, afterEach, beforeEach } from 'vitest';
import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '@keelgate/test-utils';
import { stubViewport } from '../../_components/set-viewport';
import { CatalogTab } from './catalog-tab';
import type { SyncSummary } from './sync-status-banner';

vi.mock('../../../_components/permissions-provider', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../../_components/permissions-provider')>()),
  useHasScope: () => true,
}));

beforeEach(() => stubViewport(true));
afterEach(() => vi.restoreAllMocks());

const SYNC: SyncSummary = {
  lastSyncedAt: '2026-10-01T02:00:00Z',
  modelsWithPricing: 19,
  pricingFetchFailed: false,
  isStale: false,
};

function view(sync: SyncSummary = SYNC, apiAuthoring = true) {
  return renderWithProviders(
    <CatalogTab
      initialVirtualModels={[]}
      initialProviderModels={[]}
      initialProviders={[]}
      syncSummary={sync}
      apiAuthoring={apiAuthoring}
    />,
  );
}

const newModel = () => screen.queryByRole('button', { name: 'New virtual model' });

describe('the catalog header', () => {
  it('offers a new virtual model on the first tab only', async () => {
    const user = userEvent.setup();
    view();
    expect(newModel()).toBeInTheDocument();
    await user.click(screen.getByRole('tab', { name: /^Provider models/ }));
    expect(newModel()).not.toBeInTheDocument();
  });

  it('opens the editor from it', async () => {
    const user = userEvent.setup();
    view();
    await user.click(newModel()!);
    expect(await screen.findByRole('dialog')).toHaveTextContent('New virtual model');
  });

  it('offers none where virtual models come from git only', () => {
    view(SYNC, false);
    expect(newModel()).not.toBeInTheDocument();
  });

  it('says when the prices were synced', () => {
    view();
    expect(screen.getByText(/^Prices synced Oct 1, 2026, 0 of 0 models/)).toBeInTheDocument();
  });

  it('says the prices are out of date, and since when', () => {
    view({ ...SYNC, isStale: true });
    expect(
      screen.getByText('Prices are out of date. Last synced Oct 1, 2026.'),
    ).toBeInTheDocument();
  });
});
