/** Changing what a stored trigger starts, from its Configuration tab down to the request body. */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, waitFor } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import { TriggerDetailModal } from './trigger-detail-modal';
import { mockViewport } from './viewport-test-support';
import { updateTrigger } from '../_services/triggers-api';
import { toTriggerUpdateRequest, type TriggerRoutingRow, type TriggerRow } from '../_types';
import { makeTrigger } from '../_types/fixtures';

const AGENTS = [
  { id: 'at-1', slug: 'coordinator', name: 'Coordinator' },
  { id: 'at-2', slug: 'po', name: 'Product owner' },
];
const DESCRIPTION = 'Answers questions about the product, its scope and its priorities.';
const ROUTING: TriggerRoutingRow = {
  candidates: ['at-1', 'at-2'],
  model: 'anthropic/haiku',
  router: 'chat',
  confidence: 'strict',
  fallbackAgentTypeId: 'at-1',
  joinRuns: false,
  joinKey: '',
};

let bodies: Record<string, unknown>[] = [];

function serve(models: { id: string; capabilities: string[] }[]) {
  server.use(
    http.patch('/api/triggers/t1', async ({ request }) => {
      bodies.push((await request.json()) as Record<string, unknown>);
      return HttpResponse.json({ data: { id: 't1' } });
    }),
    http.get('/api/triggers/routing/candidates', () =>
      HttpResponse.json({
        data: AGENTS.map((a) => ({ ...a, description: DESCRIPTION, runnable: true })),
      }),
    ),
    http.get('/api/models', () =>
      HttpResponse.json({
        data: models.map((m) => ({ ...m, display_name: m.id, status: 'available' })),
      }),
    ),
    http.get('*', () => HttpResponse.json({ data: [] })),
  );
}

beforeEach(() => {
  mockViewport(true);
  bodies = [];
  serve([{ id: 'anthropic/haiku', capabilities: ['chat'] }]);
});

const row = (overrides: Partial<TriggerRow> = {}) =>
  makeTrigger({ kind: 'manual', agentTypeId: 'at-1', agentSlug: 'coordinator', ...overrides });

async function openTarget(trigger: TriggerRow, canRunAgent = true) {
  renderWithProviders(
    <TriggerDetailModal
      window="24h"
      canRunAgent={canRunAgent}
      trigger={trigger}
      sources={[]}
      agents={AGENTS}
      ingestHost="api.example.com"
      onClose={vi.fn()}
      onToggleEnabled={vi.fn()}
      onDelete={vi.fn()}
      onEdit={async (t, patch) => (await updateTrigger(t.id, toTriggerUpdateRequest(patch))).error}
    />,
  );
  fireEvent.mouseDown(screen.getByRole('tab', { name: 'Configuration' }));
  fireEvent.click(await screen.findByRole('button', { name: /^Target/ }));
}

const choose = (name: string) => fireEvent.click(screen.getByRole('radio', { name }));
const tick = async (name: string) => fireEvent.click(await screen.findByRole('checkbox', { name }));
const save = () => screen.getByRole('button', { name: 'Save target' });

describe('the target of a stored trigger', () => {
  it('switches from one agent to a language model and its candidates', async () => {
    await openTarget(row({ maxParallel: 2 }));
    expect(screen.getByRole('radio', { name: 'Coordinator' })).toBeChecked();
    choose('A language model chooses');
    // The agent it had is the first candidate and the fallback.
    expect(await screen.findByRole('checkbox', { name: 'Coordinator' })).toBeChecked();
    expect(screen.getByLabelText('Fallback agent')).toHaveValue('at-1');
    await tick('Product owner');
    expect(save()).toBeDisabled();

    fireEvent.click(screen.getByRole('radio', { name: 'anthropic/haiku' }));
    fireEvent.click(save());
    await waitFor(() => expect(bodies).toHaveLength(1));
    expect(bodies[0]).toEqual({
      target_kind: 'routed',
      routing: {
        router: 'chat',
        candidates: ['at-1', 'at-2'],
        model: 'anthropic/haiku',
        confidence: 'balanced',
        fallback_agent_type_id: 'at-1',
        join_runs: false,
      },
    });
  });

  it('shows a stored router, and saves one changed setting with the rest', async () => {
    await openTarget(row({ agentTypeId: '', agentSlug: '', routing: ROUTING }));
    expect(screen.getByRole('radio', { name: 'A language model chooses' })).toBeChecked();
    expect(await screen.findByRole('checkbox', { name: 'Product owner' })).toBeChecked();
    expect(screen.queryByRole('button', { name: 'Save target' })).toBeNull();
    choose('Loose');
    fireEvent.click(save());
    await waitFor(() => expect(bodies).toHaveLength(1));
    expect(bodies[0]).toMatchObject({
      target_kind: 'routed',
      routing: { candidates: ['at-1', 'at-2'], confidence: 'loose', model: 'anthropic/haiku' },
    });
  });

  it('switches back to one agent', async () => {
    await openTarget(row({ agentTypeId: '', agentSlug: '', routing: ROUTING }));
    choose('One agent');
    expect(save()).toBeDisabled();
    choose('Product owner');
    fireEvent.click(save());
    await waitFor(() => expect(bodies).toHaveLength(1));
    expect(bodies[0]).toEqual({ target_kind: 'agent', agent_type_id: 'at-2' });
  });

  it('raises the limit when several agents may start, and says so', async () => {
    await openTarget(row({ agentTypeId: '', agentSlug: '', routing: ROUTING, maxParallel: 2 }));
    fireEvent.click(await screen.findByRole('switch', { name: /May start more than one agent/ }));
    expect(screen.getByText(/raises Max parallel runs from 2 to 3/)).toBeInTheDocument();
    fireEvent.click(save());
    await waitFor(() => expect(bodies).toHaveLength(1));
    expect(bodies[0]).toMatchObject({ max_parallel: 3, routing: { multiple: true } });
  });

  it('cannot be saved without a model of the chosen kind', async () => {
    await openTarget(row());
    choose('A decision model chooses');
    expect(await screen.findByText('No decision model is offered to you yet.')).toBeInTheDocument();
    expect(screen.getByText('No model can choose yet. Pick another target.')).toBeInTheDocument();
    expect(save()).toBeDisabled();
  });

  it('is read only for someone who may not run its agents', async () => {
    await openTarget(row({ agentTypeId: '', agentSlug: '', routing: ROUTING }), false);
    expect(screen.getByText('A language model chooses between 2 agents')).toBeInTheDocument();
    expect(screen.queryByRole('radio')).toBeNull();
  });
});
