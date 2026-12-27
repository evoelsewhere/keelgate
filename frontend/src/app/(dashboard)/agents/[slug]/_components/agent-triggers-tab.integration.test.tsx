import { describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';

vi.mock('next/navigation', () => ({
  useRouter: () => ({ push: vi.fn(), replace: vi.fn(), refresh: vi.fn() }),
  usePathname: () => '/agents/code-reviewer',
  useSearchParams: () => new URLSearchParams('tab=triggers'),
}));

import { AgentDetailProvider } from '../_context/agent-detail-context';
import { AgentTriggersTab } from './agent-triggers-tab';
import { CODE_REVIEWER } from '../../_components/agents-mock-data';
import { toAgentTypeRow } from '../../_types';
import type { AgentTypeRow } from '../../_types';

const agent = toAgentTypeRow(CODE_REVIEWER);

const trigger = {
  id: 'trg_weekly',
  tenant_id: 't1',
  kind: 'scheduled',
  name: 'weekly review digest',
  agent_type_id: agent.id,
  agent_slug: agent.slug,
  prompt_template: 'Summarise the week.',
  schedule_config: { cron_expression: '0 9 * * 1', timezone: 'UTC' },
  enabled: true,
  created_at: '2026-12-01T00:00:00Z',
  updated_at: '2026-12-01T00:00:00Z',
  max_parallel: 1,
  overflow: 'refuse',
  max_queue_depth: 0,
  timeout_seconds: 30,
  dedupe_enabled: false,
  autopause_enabled: true,
  consecutive_failures: 0,
  pending_count: 0,
};

/** Serves the tab's reads; `triggers` answers the trigger list, call by call. */
function serve(...triggers: (typeof trigger)[][] | [Response]) {
  let call = 0;
  server.use(
    http.get('/api/triggers', () => {
      const answer = triggers[Math.min(call, triggers.length - 1)]!;
      call += 1;
      return answer instanceof Response
        ? answer.clone()
        : HttpResponse.json({ data: { triggers: answer, stats: null } });
    }),
    http.get('/api/trigger-sources', () => HttpResponse.json({ data: [] })),
    http.get('/api/trigger-deliveries', () => HttpResponse.json({ data: [] })),
    http.get('/api/agents/types', () => HttpResponse.json({ data: [CODE_REVIEWER] })),
  );
}

const renderTab = (row: AgentTypeRow = agent, mayCreate?: boolean, scopes?: string[]) =>
  renderWithProviders(
    <AgentDetailProvider
      initialAgent={row}
      initialRuns={[]}
      initialNextCursor={null}
      initialStateCounts={null}
      initialError={null}
      initialStatus="success"
    >
      <AgentTriggersTab {...(mayCreate !== undefined && { mayCreate })} />
    </AgentDetailProvider>,
    scopes && { scopes },
  );

describe('AgentTriggersTab', () => {
  it('lets who writes the triggers of the factory make one here', async () => {
    serve([trigger]);
    const scopes = [`triggers:agents:${agent.slug}:read`];
    const { unmount } = renderTab(agent, false, scopes);
    expect(await screen.findByRole('button', { name: 'New trigger' })).toBeDisabled();
    unmount();
    renderTab(agent, true, scopes);
    expect(await screen.findByRole('button', { name: 'New trigger' })).toBeEnabled();
  });

  it('does not repeat the tab name, and offers New trigger after the search', async () => {
    serve([trigger]);
    renderTab();
    const search = await screen.findByRole('searchbox', { name: /Search/ }).catch(() => null);
    const input = search ?? screen.getByRole('textbox', { name: /Search/ });
    const create = screen.getByRole('button', { name: 'New trigger' });
    expect(input.compareDocumentPosition(create) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(screen.queryByRole('heading', { name: 'Triggers' })).not.toBeInTheDocument();
    expect(screen.getByText('Last 24 hours')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: '24h' })).toHaveAttribute('aria-pressed', 'true');
  });

  it('leaves the period out while the agent has no trigger', async () => {
    serve([]);
    renderTab();
    expect(await screen.findByText('No triggers for this agent')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'New trigger' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: '24h' })).not.toBeInTheDocument();
  });

  it('says that the triggers did not load and reads them again', async () => {
    serve(new Response(JSON.stringify({ message: 'Triggers are unavailable' }), { status: 500 }));
    renderTab();
    expect(await screen.findByText('Triggers did not load')).toBeInTheDocument();
    serve([trigger]);
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByText('weekly review digest')).toBeInTheDocument();
  });

  it('says why a delegated agent has no triggers', () => {
    serve([]);
    renderTab({ ...agent, identityMode: 'delegated' });
    expect(screen.getByText('Delegated agents cannot be triggered')).toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: 'Triggers' })).not.toBeInTheDocument();
  });

  it('says in the open dialog that a run is queued, and shows its delivery', async () => {
    const byHand = { ...trigger, id: 'trg_hand', kind: 'manual', name: 'by hand', can_fire: true };
    serve([byHand]);
    const fires: string[] = [];
    server.use(
      http.post('/api/triggers/:id/fire', ({ params }) => {
        fires.push(String(params.id));
        return HttpResponse.json({ data: { delivery_id: 'dlv_1' } }, { status: 202 });
      }),
      http.get('/api/trigger-deliveries', () =>
        HttpResponse.json({
          data: {
            deliveries: fires.map(() => ({
              id: 'dlv_1',
              kind: 'manual',
              status: 'verified',
              received_at: '2026-12-01T00:00:00Z',
              trigger_id: 'trg_hand',
              runs: [],
            })),
          },
        }),
      ),
    );
    renderTab();
    await userEvent.click(await screen.findByText('by hand'));
    const dialog = await screen.findByRole('dialog');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Run now' }));
    expect(await within(dialog).findByText(/^by hand: queued/)).toBeInTheDocument();
    expect(await within(dialog).findByText('Verified')).toBeInTheDocument();
    await waitFor(() =>
      expect(within(dialog).getByRole('button', { name: 'Run now' })).toBeEnabled(),
    );
    expect(fires).toEqual(['trg_hand']);
  });

  it('keeps the dialog and its unsaved edit when the trigger is turned off', async () => {
    const editable = { ...trigger, name: 'digest' };
    serve([editable], [{ ...editable, enabled: false }]);
    const patches: unknown[] = [];
    server.use(
      http.patch('/api/triggers/:id', async ({ request }) => {
        patches.push(await request.json());
        return HttpResponse.json({ data: { ...editable, enabled: false } });
      }),
    );
    renderTab();
    await userEvent.click(await screen.findByText('digest'));
    const dialog = await screen.findByRole('dialog');
    await userEvent.click(within(dialog).getByRole('tab', { name: 'Configuration' }));
    const name = await within(dialog).findByLabelText(/Trigger name/);
    fireEvent.change(name, { target: { value: 'digest of the week' } });

    await userEvent.click(within(dialog).getByRole('switch', { name: 'Disable digest' }));
    expect(await within(dialog).findByRole('switch', { name: 'Enable digest' })).not.toBeChecked();
    expect(patches).toEqual([{ enabled: false }]);
    expect(within(dialog).getByText('Unsaved changes')).toBeInTheDocument();
    expect(within(dialog).getByLabelText(/Trigger name/)).toHaveValue('digest of the week');
  });
});
