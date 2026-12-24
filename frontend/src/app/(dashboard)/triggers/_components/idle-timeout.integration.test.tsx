/** A trigger's idle timeout from the wizard and its page, down to the request body. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, waitFor } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import { TriggerDetailModal } from './trigger-detail-modal';
import { mockViewport } from './viewport-test-support';
import { createFromWizardDraft } from '../_services/create-from-wizard';
import { updateTrigger } from '../_services/triggers-api';
import { initialState, toDraft } from './trigger-wizard/wizard-state';
import { TRIGGER_KINDS } from './trigger-wizard/kinds';
import { toTriggerUpdateRequest, type TriggerRow } from '../_types';
import { makeTrigger } from '../_types/fixtures';

let bodies: Record<string, unknown>[] = [];

beforeEach(() => {
  mockViewport(true);
  bodies = [];
  const record = async ({ request }: { request: Request }) => {
    bodies.push((await request.json()) as Record<string, unknown>);
    return HttpResponse.json({ data: { id: 't1' } });
  };
  server.use(
    http.post('/api/triggers', record),
    http.patch('/api/triggers/t1', record),
    http.get('*', () => HttpResponse.json({ data: [] })),
  );
});

async function openDelivery(row: TriggerRow) {
  renderWithProviders(
    <TriggerDetailModal
      window="24h"
      canRunAgent
      trigger={row}
      sources={[]}
      ingestHost="api.example.com"
      onClose={vi.fn()}
      onToggleEnabled={vi.fn()}
      onDelete={vi.fn()}
      onEdit={async (t, patch) => (await updateTrigger(t.id, toTriggerUpdateRequest(patch))).error}
    />,
  );
  fireEvent.mouseDown(screen.getByRole('tab', { name: 'Configuration' }));
  fireEvent.click(await screen.findByRole('button', { name: /^Delivery/ }));
}

const toggle = () => screen.getByRole('switch', { name: /Idle timeout/ });
const input = () => screen.getByLabelText('Idle timeout in seconds') as HTMLInputElement;
const save = () => screen.getByRole('button', { name: 'Save delivery' });
const row = (overrides: Partial<TriggerRow> = {}) => makeTrigger({ kind: 'manual', ...overrides });

describe('the idle timeout of a trigger', () => {
  it('is created with the value, or without the field for the default', async () => {
    const draft = (idleTimeoutSecs: number | null) =>
      toDraft(TRIGGER_KINDS.manual, {
        ...initialState(TRIGGER_KINDS.manual, []),
        name: 'nightly',
        promptTemplate: 'go',
        agentTypeId: 'at-1',
        idleTimeoutSecs,
      });
    await createFromWizardDraft(draft(900), { ingestHost: 'api.example.com' });
    await createFromWizardDraft(draft(null), { ingestHost: 'api.example.com' });
    expect(bodies[0]).toMatchObject({ idle_timeout_secs: 900 });
    expect(bodies[1]).not.toHaveProperty('idle_timeout_secs');
  });

  it('is refused at the field outside its limits, then saved', async () => {
    await openDelivery(row());
    expect(toggle()).not.toBeChecked();
    fireEvent.click(toggle());
    expect(input()).toHaveValue('300');
    fireEvent.change(input(), { target: { value: '90000' } });
    expect(screen.getByText(/whole number from 1 to 86400/)).toBeInTheDocument();
    expect(save()).toBeDisabled();
    fireEvent.change(input(), { target: { value: '600' } });
    fireEvent.click(save());
    await waitFor(() => expect(bodies).toHaveLength(1));
    expect(bodies[0]).toMatchObject({ idle_timeout_secs: 600 });
  });

  it.each([
    ['switched off', () => fireEvent.click(toggle())],
    ['emptied', () => fireEvent.change(input(), { target: { value: '' } })],
  ])('is cleared with 0 when %s', async (_, clear) => {
    await openDelivery(row({ idleTimeoutSecs: 600 }));
    expect(input()).toHaveValue('600');
    clear();
    fireEvent.click(save());
    await waitFor(() => expect(bodies).toHaveLength(1));
    expect(bodies[0]).toMatchObject({ idle_timeout_secs: 0 });
  });

  it('is left alone by a save that does not change it', async () => {
    await openDelivery(row({ idleTimeoutSecs: 600 }));
    fireEvent.click(screen.getByRole('switch', { name: /Suppress duplicates/ }));
    fireEvent.click(save());
    await waitFor(() => expect(bodies).toHaveLength(1));
    expect(bodies[0]).not.toHaveProperty('idle_timeout_secs');
  });
});
