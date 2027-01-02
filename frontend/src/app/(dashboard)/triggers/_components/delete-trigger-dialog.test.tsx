import { describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';

const api = vi.hoisted(() => ({ listTriggers: vi.fn() }));
vi.mock('../_services/triggers-api', () => api);
vi.mock('../../_components/permissions-provider', () => ({
  useHasScope: () => true,
  useTenantLocked: () => false,
}));

import { DeleteTriggerDialog } from './delete-trigger-dialog';
import { DeleteSource } from './trigger-wizard/kinds/delete-source';
import { makeTrigger } from '../_types/fixtures';
import type { SourceRow } from '../_types';

const source = (method: string): SourceRow => ({
  id: 'src-1',
  name: 'orders',
  provider: 'generic',
  category: 'webhook',
  config: { verification: { method } },
  enabled: true,
  createdAt: '2026-07-01T00:00:00Z',
  rejectionCount: 0,
  lastRejectionAt: null,
  lastRejectionReason: null,
  declared: false,
});

describe.each([
  ['google_id_token', /its trust in the service account ends/, false],
  ['bearer', /its signing secret is removed/, true],
])('deleting a %s source', (method, says, namesSecret) => {
  it('is described by the trigger delete dialog', async () => {
    api.listTriggers.mockResolvedValue({ triggers: [], error: null });
    render(
      <DeleteTriggerDialog
        trigger={makeTrigger({ sourceId: 'src-1' })}
        sources={[source(method)]}
        description="Stops all future deliveries."
        confirming={false}
        error={null}
        onConfirm={vi.fn()}
        onClose={vi.fn()}
      />,
    );
    expect(await screen.findByText(says)).toBeInTheDocument();
    expect(screen.queryByText(/signing secret/) !== null).toBe(namesSecret);
  });

  it('is described by the wizard', async () => {
    render(
      <DeleteSource
        source={source(method)}
        removal={{ triggersOn: () => [], remove: vi.fn() }}
        onDeleted={vi.fn()}
      />,
    );
    screen.getByRole('button', { name: 'Delete source' }).click();
    expect(await screen.findByText(says)).toBeInTheDocument();
    expect(screen.queryByText(/signing secret/) !== null).toBe(namesSecret);
  });
});
