/** Unit tests for the builder's draft saver around the create: nothing writes the draft after it. */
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

describe('useAgentBuilder draft after create', () => {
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
