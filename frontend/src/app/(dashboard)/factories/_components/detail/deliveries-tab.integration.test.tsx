import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import { setViewportWidth } from '@keelgate/test-utils/viewport';

vi.mock('next/navigation', () => ({
  useRouter: () => ({ push: vi.fn(), replace: vi.fn(), refresh: vi.fn() }),
  usePathname: () => '/factories/factory-desk',
  useSearchParams: () => new URLSearchParams(),
}));

import { DeliveriesTab } from './deliveries-tab';
import { toTriggerRow } from '../../../triggers/_types';
import { flowModel } from '../../_lib/flow-model';
import { DESK, DESK_AGENTS, DESK_DELIVERIES, DESK_TRIGGERS, SOURCES } from '../factories-mock-data';

const parts = {
  agents: DESK_AGENTS,
  triggers: [
    ...DESK_TRIGGERS.map(toTriggerRow),
    // One of another factory, which must not count here.
    toTriggerRow({ ...DESK_TRIGGERS[0]!, id: 'tr-stranger', name: 'stranger' }),
  ],
};
const model = flowModel(DESK, parts, null);
const onStep = vi.fn();
let asked: URLSearchParams[];

const open = (step: string | null = null, scopes?: string[], from = parts) =>
  renderWithProviders(
    <DeliveriesTab
      factory={DESK}
      parts={from}
      model={model}
      step={step}
      onStep={onStep}
      onChanged={vi.fn()}
    />,
    scopes && { scopes },
  );

beforeEach(() => {
  asked = [];
  onStep.mockClear();
  setViewportWidth(1440);
  document.body.removeAttribute('style');
  server.use(
    http.get('/api/trigger-sources', () => HttpResponse.json({ data: SOURCES })),
    http.get('/api/trigger-deliveries', ({ request }) => {
      const q = new URL(request.url).searchParams;
      asked.push(q);
      const ids = q.getAll('trigger_id');
      return HttpResponse.json({
        data: {
          deliveries: DESK_DELIVERIES().filter((d) => ids.includes(d.trigger_id!)),
          next_cursor: null,
        },
      });
    }),
  );
});

describe('the deliveries of a factory', () => {
  it('are those that reached its triggers and no others', async () => {
    open();
    expect(await screen.findByText('desk-assigned')).toBeInTheDocument();
    const says = 'What reached the triggers of this factory';
    expect(screen.getByText(`${says} in the last 7 days`)).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: 'All' }));
    expect(screen.getByText(says)).toBeInTheDocument();
    expect(await screen.findByText('desk-assigned')).toBeInTheDocument();
    expect(screen.getAllByText('desk-build')).toHaveLength(2);
    expect(asked[0]!.getAll('trigger_id')).toHaveLength(DESK_TRIGGERS.length);
    expect(asked[0]!.getAll('trigger_id')).not.toContain('tr-stranger');
  });

  it('are narrowed to a status, a person and a step', async () => {
    open('build');
    await screen.findByText('desk-assigned');
    expect(screen.queryByText('desk-build-check')).not.toBeInTheDocument();
    expect(screen.getByText(/What reached the triggers of Build/)).toBeInTheDocument();
    await userEvent.selectOptions(
      screen.getByRole('combobox', { name: 'Filter deliveries by status' }),
      'Failed',
    );
    await waitFor(() => expect(asked.at(-1)!.get('status')).toBe('failed'));
    await userEvent.selectOptions(
      await screen.findByRole('combobox', { name: 'Filter deliveries by person' }),
      'From Maya Chen',
    );
    await waitFor(() => expect(asked.at(-1)!.get('sender_user')).toBe('usr_9d51a3'));
    expect(asked.at(-1)!.getAll('trigger_id')).toContain('tr-desk-assigned');
    await userEvent.selectOptions(
      screen.getByRole('combobox', { name: 'Filter deliveries by step' }),
      'Every step',
    );
    expect(onStep).toHaveBeenCalledWith(null);
  });

  it('open onto what came of them', async () => {
    open();
    await userEvent.click(await screen.findByText('desk-assigned'));
    const panel = within(await screen.findByRole('dialog'));
    expect(panel.getByText(/reached its budget of \$100.00/)).toBeInTheDocument();
  });

  it('can be sent again by who writes the triggers of the factory alone, for that trigger', async () => {
    const sent = vi.fn();
    server.use(
      http.post('/api/trigger-deliveries/:id/redeliver', async ({ request }) => {
        sent(await request.json());
        return HttpResponse.json({ data: { delivery_id: 'd-new' } }, { status: 202 });
      }),
    );
    const scopes = ['triggers:agents:builder:read', 'triggers:agents:builder:write'];
    const again = async (canEdit: boolean) => {
      const view = open(null, scopes, {
        ...parts,
        triggers: parts.triggers.map((t) => ({ ...t, canEdit })),
      });
      await userEvent.click(await screen.findByText('desk-assigned'));
      return { view, button: await screen.findByRole('button', { name: 'Redeliver' }) };
    };
    const reader = await again(false);
    expect(reader.button).toBeDisabled();
    reader.view.unmount();
    const writer = await again(true);
    await userEvent.click(writer.button);
    await waitFor(() => expect(sent).toHaveBeenCalledWith({ trigger_id: 'tr-desk-assigned' }));
  });

  it('are not shown to who may not see triggers', () => {
    open(null, ['agents:types:read']);
    expect(screen.getByText('You may not see triggers')).toBeInTheDocument();
    expect(asked).toEqual([]);
  });
});
