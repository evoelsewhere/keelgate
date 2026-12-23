/** Unit tests for the builder's bundle rule: a draft's slug for a deleted bundle is dropped on create. */
import { describe, expect, it, vi } from 'vitest';
import { act, renderHook, waitFor } from '@testing-library/react';
import type { CreateAgentTypeRequest } from '@keelgate/shared/api';

const api = vi.hoisted(() => ({
  createAgentType: vi.fn(),
  createDraft: vi.fn(),
  deleteDraft: vi.fn(),
  fetchConnections: vi.fn(),
  fetchDraft: vi.fn(),
  fetchEnvironments: vi.fn(),
  fetchMcpCatalogue: vi.fn(),
  fetchModels: vi.fn(),
  fetchSkillBundles: vi.fn(),
  updateDraft: vi.fn(),
}));
vi.mock('../_services/agents-api', () => api);
vi.mock('../../_components/permissions-provider', () => ({
  usePermissions: () => ({ scopes: ['agents:types:write'], loaded: true }),
}));

import { useAgentBuilder } from './use-agent-builder';

describe('useAgentBuilder bundles', () => {
  it('drops a slug the bundle list no longer has before it creates the agent', async () => {
    const empty = { data: [], error: null };
    api.fetchModels.mockResolvedValue(empty);
    api.fetchConnections.mockResolvedValue(empty);
    api.fetchEnvironments.mockResolvedValue(empty);
    api.fetchMcpCatalogue.mockResolvedValue({ data: { servers: [], catalog: [] }, error: null });
    api.fetchSkillBundles.mockResolvedValue({ data: [{ slug: 'kept', skills: [] }], error: null });
    api.createDraft.mockResolvedValue({ draft: null, error: null });
    api.createAgentType.mockResolvedValue({ agentType: { id: 'a1' }, error: null });

    const { result } = renderHook(() => useAgentBuilder({ initialDraftId: null }));
    await waitFor(() => expect(result.current.catalogues.status.bundles).toBe('success'));
    act(() => {
      result.current.setName('Docs Writer');
      result.current.setField('modelId', 'model-a');
      result.current.setField('systemPrompt', 'Write docs.');
      result.current.setField('bundles', ['kept', 'deleted']);
    });
    api.fetchSkillBundles.mockResolvedValue({
      data: [
        { slug: 'kept', skills: [] },
        { slug: 'new', skills: [] },
      ],
      error: null,
    });
    await act(async () => {
      window.dispatchEvent(new Event('focus'));
    });
    expect(result.current.catalogues.bundles.map((b) => b.slug)).toEqual(['kept', 'new']);
    expect(result.current.fields.bundles).toEqual(['kept', 'deleted']);
    await act(() => result.current.submit());

    const sent = api.createAgentType.mock.calls[0]![0] as CreateAgentTypeRequest;
    expect(sent.bundles).toEqual(['kept']);
    expect(sent.reasoning_effort).toBeUndefined();
  });
});

describe('useAgentBuilder effort', () => {
  const models = [{ id: 'model-a', reasoning_efforts: ['low', 'high'] }];
  const ready = () => {
    const empty = { data: [], error: null };
    api.fetchModels.mockResolvedValue({ data: models, error: null });
    api.fetchConnections.mockResolvedValue(empty);
    api.fetchEnvironments.mockResolvedValue(empty);
    api.fetchSkillBundles.mockResolvedValue(empty);
    api.fetchMcpCatalogue.mockResolvedValue({ data: { servers: [], catalog: [] }, error: null });
    api.createDraft.mockResolvedValue({ draft: null, error: null });
    api.createAgentType.mockReset().mockResolvedValue({ agentType: { id: 'a1' }, error: null });
  };

  it('restores a draft’s effort, saves it and sends it on create', async () => {
    ready();
    const payload = {
      name: 'Docs Writer',
      slug: 'docs-writer',
      model_id: 'model-a',
      system_prompt: 'Write docs.',
      reasoning_effort: 'high',
    };
    api.fetchDraft.mockResolvedValue({ draft: { id: 'd1', payload } });
    api.updateDraft.mockResolvedValue({ draft: { id: 'd1' }, error: null });

    const { result } = renderHook(() => useAgentBuilder({ initialDraftId: 'd1' }));
    await waitFor(() => expect(result.current.fields.reasoningEffort).toBe('high'));
    act(() => result.current.saveNow());
    act(() => result.current.setField('reasoningEffort', 'low'));
    act(() => result.current.saveNow());
    await waitFor(() =>
      expect(api.updateDraft).toHaveBeenLastCalledWith(
        'd1',
        expect.objectContaining({ reasoning_effort: 'low' }),
      ),
    );
    await act(() => result.current.submit());
    const sent = api.createAgentType.mock.calls[0]![0] as CreateAgentTypeRequest;
    expect(sent.reasoning_effort).toBe('low');
  });

  it('does not send a level the draft’s model no longer takes', async () => {
    ready();
    api.fetchDraft.mockResolvedValue({
      draft: { id: 'd2', payload: { model_id: 'model-a', reasoning_effort: 'max' } },
    });
    const { result } = renderHook(() => useAgentBuilder({ initialDraftId: 'd2' }));
    await waitFor(() => expect(result.current.catalogues.status.models).toBe('success'));
    await waitFor(() => expect(result.current.fields.modelId).toBe('model-a'));
    expect(result.current.fields.reasoningEffort).toBe('');
  });
});

describe('useAgentBuilder idle timeout', () => {
  it('restores a draft’s timeout, sends it on create and refuses a bad one', async () => {
    const empty = { data: [], error: null };
    api.fetchModels.mockResolvedValue(empty);
    api.fetchConnections.mockResolvedValue(empty);
    api.fetchEnvironments.mockResolvedValue(empty);
    api.fetchSkillBundles.mockResolvedValue(empty);
    api.fetchMcpCatalogue.mockResolvedValue({ data: { servers: [], catalog: [] }, error: null });
    api.createAgentType.mockReset().mockResolvedValue({ agentType: { id: 'a1' }, error: null });
    api.updateDraft.mockResolvedValue({ draft: { id: 'd3' }, error: null });
    api.fetchDraft.mockResolvedValue({
      draft: {
        id: 'd3',
        payload: {
          name: 'Docs Writer',
          slug: 'docs-writer',
          model_id: 'model-a',
          system_prompt: 'Write docs.',
          idle_timeout_secs: 300,
        },
      },
    });

    const { result } = renderHook(() => useAgentBuilder({ initialDraftId: 'd3' }));
    await waitFor(() => expect(result.current.fields.idleTimeoutOn).toBe(true));
    expect(result.current.fields.idleTimeoutSecs).toBe('300');

    act(() => result.current.setField('idleTimeoutSecs', '90000'));
    expect(result.current.createBlockers).toContain('Guardrails need a valid idle timeout.');
    act(() => result.current.setField('idleTimeoutSecs', '600'));
    await act(() => result.current.submit());

    const sent = api.createAgentType.mock.calls[0]![0] as CreateAgentTypeRequest;
    expect(sent.idle_timeout_secs).toBe(600);
  });
});
