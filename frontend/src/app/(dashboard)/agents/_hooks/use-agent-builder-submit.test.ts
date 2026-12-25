/** Unit tests for the builder's create: nothing writes the draft after it, and no bad budget gets through. */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, renderHook } from '@testing-library/react';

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

import type { CreateAgentTypeRequest } from '@keelgate/shared/api';
import { useAgentBuilder } from './use-agent-builder';

const saved = { draft: { id: 'd1' }, error: null };
const made = { agentType: { id: 'a1' }, error: null };

/** A promise the test settles itself, to hold a request in flight. */
function held<T>() {
  let settle!: (value: T) => void;
  const promise = new Promise<T>((resolve) => {
    settle = resolve;
  });
  return { promise, settle };
}

const wait = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));

async function builder() {
  const hook = renderHook(() => useAgentBuilder({ initialDraftId: null }));
  await wait(0);
  act(() => {
    hook.result.current.setName('Docs Writer');
    hook.result.current.setField('modelId', 'model-a');
    hook.result.current.setField('systemPrompt', 'Write docs.');
  });
  return hook;
}

beforeEach(() => {
  vi.useFakeTimers();
  vi.resetAllMocks();
  const empty = { data: [], error: null };
  api.fetchModels.mockResolvedValue(empty);
  api.fetchConnections.mockResolvedValue(empty);
  api.fetchEnvironments.mockResolvedValue(empty);
  api.fetchSkillBundles.mockResolvedValue(empty);
  api.fetchMcpCatalogue.mockResolvedValue({ data: { servers: [], catalog: [] }, error: null });
  api.createDraft.mockResolvedValue(saved);
  api.updateDraft.mockResolvedValue(saved);
  api.createAgentType.mockResolvedValue(made);
});
afterEach(() => {
  vi.useRealTimers();
});

describe('useAgentBuilder draft after create', () => {
  it('drops the armed saves when it creates the agent', async () => {
    const { result } = await builder();
    await wait(10_000);
    act(() => result.current.setField('systemPrompt', 'Write good docs.'));
    await act(() => result.current.submit());
    await wait(60_000);

    expect(api.deleteDraft).toHaveBeenCalledWith('d1');
    expect(api.updateDraft).not.toHaveBeenCalled();
  });

  it('deletes the draft only after the write in flight, and writes no more', async () => {
    const write = held<typeof saved>();
    api.createDraft.mockReturnValue(write.promise);
    const { result } = await builder();
    await wait(10_000);
    // A change while the first write is in flight would be written after it.
    act(() => result.current.setField('systemPrompt', 'Write good docs.'));
    let submitted!: Promise<void>;
    act(() => {
      submitted = result.current.submit();
    });
    await wait(10_000);
    expect(api.deleteDraft).not.toHaveBeenCalled();

    await act(async () => {
      write.settle(saved);
      await submitted;
    });
    await wait(60_000);
    expect(api.deleteDraft).toHaveBeenCalledWith('d1');
    expect(api.updateDraft).not.toHaveBeenCalled();
  });

  it('writes nothing for a change or a leave after the create', async () => {
    const { result } = await builder();
    await act(() => result.current.submit());
    act(() => result.current.setField('systemPrompt', 'Late.'));
    act(() => result.current.saveNow());
    act(() => {
      window.dispatchEvent(new Event('pagehide'));
    });
    await wait(60_000);

    expect(api.createDraft).not.toHaveBeenCalled();
    expect(api.updateDraft).not.toHaveBeenCalled();
  });

  it('saves again after a create that failed', async () => {
    api.createAgentType.mockResolvedValue({ agentType: null, error: 'slug taken' });
    const { result } = await builder();
    await act(() => result.current.submit());
    await wait(10_000);

    expect(api.createDraft).toHaveBeenCalledTimes(1);
  });
});

describe('useAgentBuilder budgets', () => {
  it('creates nothing while a switched-on amount is not a number above 0', async () => {
    const { result } = await builder();
    act(() => {
      result.current.setField('agentBudgetOn', true);
      result.current.setField('agentBudgetUsd', '1,000');
    });
    expect(result.current.createBlockers).toEqual(['Guardrails need a valid agent budget.']);
    await act(() => result.current.submit());
    expect(api.createAgentType).not.toHaveBeenCalled();

    act(() => result.current.setField('agentBudgetUsd', '1000'));
    expect(result.current.createBlockers).toEqual([]);
    await act(() => result.current.submit());
    const sent = api.createAgentType.mock.calls[0]![0] as CreateAgentTypeRequest;
    expect(sent.budget).toEqual({ limit_usd: 1000, reset_cadence: 'monthly' });
    expect(sent).not.toHaveProperty('_builder');
  });

  it('resumes a draft with the amount as typed, still on and still refused', async () => {
    const { result } = await builder();
    act(() => {
      result.current.setField('agentBudgetOn', true);
      result.current.setField('agentBudgetUsd', '1,000');
    });
    await wait(10_000);
    const payload: unknown = api.createDraft.mock.calls[0]![0];
    api.fetchDraft.mockResolvedValue({ draft: { id: 'd1', payload } });

    const resumed = renderHook(() => useAgentBuilder({ initialDraftId: 'd1' }));
    await wait(0);
    expect(resumed.result.current.fields.agentBudgetOn).toBe(true);
    expect(resumed.result.current.fields.agentBudgetUsd).toBe('1,000');
    expect(resumed.result.current.createBlockers).toEqual([
      'Guardrails need a valid agent budget.',
    ]);
  });
});

describe('useAgentBuilder capacity', () => {
  it.each(['abc', '0', '2.5', ''])('creates nothing with a capacity of "%s"', async (capacity) => {
    const { result } = await builder();
    act(() => {
      result.current.setField('capacity', capacity);
      result.current.setField('capacityOn', true);
    });
    expect(result.current.createBlockers).toEqual(['Guardrails need a valid capacity.']);
    await act(() => result.current.submit());
    expect(api.createAgentType).not.toHaveBeenCalled();
  });
});

describe('useAgentBuilder draft that does not load', () => {
  it('says why, and reads it again when asked', async () => {
    api.fetchDraft.mockResolvedValueOnce({ draft: null, error: 'draft not found' });
    const { result } = renderHook(() => useAgentBuilder({ initialDraftId: 'd9' }));
    await wait(0);
    expect(result.current.draftError).toBe('draft not found');

    api.fetchDraft.mockResolvedValueOnce({
      draft: { id: 'd9', payload: { name: 'Docs Writer' } },
      error: null,
    });
    act(() => result.current.reloadDraft());
    await wait(0);
    expect(result.current.draftError).toBeNull();
    expect(result.current.fields.name).toBe('Docs Writer');
  });
});

describe('useAgentBuilder repositories', () => {
  it('creates nothing while Selected has no repository', async () => {
    const { result } = await builder();
    const github = { connection: 'github', actions: ['issues:read'] };
    act(() => result.current.setField('connectors', [{ ...github, resources: [] }]));
    expect(result.current.createBlockers).toEqual([
      'Tools & access: add a repository under github, or choose all of them.',
    ]);
    await act(() => result.current.submit());
    expect(api.createAgentType).not.toHaveBeenCalled();

    act(() => result.current.setField('connectors', [{ ...github, resources: ['widgets'] }]));
    expect(result.current.createBlockers).toEqual([]);
  });
});
