/** Unit tests for the Configure save's bundle rule: `bundles` is sent only when it changed. */
import { describe, expect, it, vi } from 'vitest';
import { act, renderHook, waitFor } from '@testing-library/react';
import type { UpdateAgentTypeRequest } from '@keelgate/shared/api';
import { CODE_REVIEWER, MODELS_CATALOGUE } from '../../_components/agents-mock-data';
import { toAgentTypeRow } from '../../_types';

const agent = toAgentTypeRow({ ...CODE_REVIEWER, bundles: ['code-review-kit'] });

const detail = vi.hoisted(() => ({
  updateAgentType: vi.fn(),
  fetchAgentDetail: vi.fn(),
  previewEffectiveAccess: vi.fn(),
}));
vi.mock('../_services/agent-detail-api', () => detail);
vi.mock('../../_services/agents-api', () => {
  const empty = () => Promise.resolve({ data: [], error: null });
  return {
    fetchModels: () => Promise.resolve({ data: MODELS_CATALOGUE, error: null }),
    fetchConnections: empty,
    fetchEnvironments: empty,
    fetchSkillBundles: empty,
    fetchMcpCatalogue: () => Promise.resolve({ data: { servers: [], catalog: [] }, error: null }),
  };
});
vi.mock('../_context/agent-detail-context', () => ({
  useAgentDetailContext: () => ({ agent, applyAgent: vi.fn(), deleteAgent: vi.fn() }),
}));
vi.mock('next/navigation', () => ({ useRouter: () => ({ push: vi.fn() }) }));

import { useAgentConfiguration } from './use-agent-configuration';

const sentBodies = () =>
  detail.updateAgentType.mock.calls.map((call) => call[1] as UpdateAgentTypeRequest);

describe('useAgentConfiguration bundles', () => {
  it('leaves bundles out of a save that did not change them, and sends a change', async () => {
    detail.updateAgentType.mockResolvedValue({ agentType: agent, error: null });
    detail.fetchAgentDetail.mockResolvedValue({ agentType: null, error: 'skip' });
    detail.previewEffectiveAccess.mockResolvedValue({ access: null, error: null });
    const { result } = renderHook(() => useAgentConfiguration());

    act(() => result.current.setName('Renamed'));
    await act(() => result.current.handleSave());
    act(() => result.current.setBundles(['code-review-kit', 'office-documents']));
    await act(() => result.current.handleSave());

    const [rename, assign] = sentBodies();
    expect(rename).not.toHaveProperty('bundles');
    expect(assign?.bundles).toEqual(['code-review-kit', 'office-documents']);
  });
});

describe('useAgentConfiguration texts', () => {
  it('is clean after a save of texts that end in blanks, which are no change', async () => {
    detail.updateAgentType.mockReset().mockResolvedValue({ agentType: agent, error: null });
    detail.fetchAgentDetail.mockResolvedValue({ agentType: null, error: 'skip' });
    detail.previewEffectiveAccess.mockResolvedValue({ access: null, error: null });
    const { result } = renderHook(() => useAgentConfiguration());

    act(() => result.current.setSystemPrompt('Read the diff first.\n'));
    expect(result.current.changes).toEqual(['the instructions']);
    await act(() => result.current.handleSave());
    expect(sentBodies()[0]?.system_prompt).toBe('Read the diff first.');
    expect(result.current.changes).toEqual([]);

    act(() => result.current.setName(`${result.current.name} `));
    expect(result.current.isDirty).toBe(false);
  });

  it('refuses an empty display name', async () => {
    detail.updateAgentType.mockReset();
    detail.previewEffectiveAccess.mockResolvedValue({ access: null, error: null });
    const { result } = renderHook(() => useAgentConfiguration());

    act(() => result.current.setName('  '));
    let saved = true;
    await act(async () => {
      saved = await result.current.handleSave();
    });
    expect(saved).toBe(false);
    expect(result.current.saveError).toBe('Enter a display name.');
    expect(result.current.saveErrorSection).toBe('identity');
    expect(sentBodies()).toHaveLength(0);
  });
});

describe('useAgentConfiguration effort', () => {
  it('names a changed effort, sends it, and sends an empty one to clear it', async () => {
    detail.updateAgentType.mockReset().mockResolvedValue({ agentType: agent, error: null });
    detail.fetchAgentDetail.mockResolvedValue({ agentType: null, error: 'skip' });
    detail.previewEffectiveAccess.mockResolvedValue({ access: null, error: null });
    const { result } = renderHook(() => useAgentConfiguration());

    act(() => result.current.setReasoningEffort('high'));
    expect(result.current.changes).toEqual(['the effort']);
    act(() => result.current.handleDiscard());
    expect(result.current.reasoningEffort).toBe('');

    act(() => result.current.setReasoningEffort('high'));
    await act(() => result.current.handleSave());
    act(() => result.current.setReasoningEffort(''));
    await act(() => result.current.handleSave());

    expect(sentBodies().map((body) => body.reasoning_effort)).toEqual(['high', '']);
  });
});

describe('useAgentConfiguration idle timeout', () => {
  it('sends a set timeout once, clears it with zero and refuses a bad one', async () => {
    detail.updateAgentType.mockReset().mockResolvedValue({ agentType: agent, error: null });
    detail.fetchAgentDetail.mockResolvedValue({ agentType: null, error: 'skip' });
    detail.previewEffectiveAccess.mockResolvedValue({ access: null, error: null });
    const { result } = renderHook(() => useAgentConfiguration());

    act(() => result.current.setName('Renamed'));
    await act(() => result.current.handleSave());
    act(() => result.current.setIdleTimeoutOn(true));
    act(() => result.current.setIdleTimeoutInput('300'));
    expect(result.current.changes).toEqual(['the idle timeout']);
    await act(() => result.current.handleSave());
    act(() => result.current.setIdleTimeoutOn(false));
    await act(() => result.current.handleSave());

    expect(sentBodies().map((body) => body.idle_timeout_secs)).toEqual([undefined, 300, 0]);

    act(() => result.current.setIdleTimeoutOn(true));
    act(() => result.current.setIdleTimeoutInput(''));
    await act(() => result.current.handleSave());
    expect(result.current.saveError).toContain('1 to 86400');
    expect(sentBodies()).toHaveLength(3);
  });
});

describe('useAgentConfiguration budgets', () => {
  it('refuses an amount that is not a number, and sends the one that is', async () => {
    detail.updateAgentType.mockReset().mockResolvedValue({ agentType: agent, error: null });
    detail.fetchAgentDetail.mockResolvedValue({ agentType: null, error: 'skip' });
    detail.previewEffectiveAccess.mockResolvedValue({ access: null, error: null });
    const { result } = renderHook(() => useAgentConfiguration());

    act(() => result.current.setBudget('agentBudgetUsd', '1,000'));
    let saved = true;
    await act(async () => {
      saved = await result.current.handleSave();
    });
    expect(saved).toBe(false);
    expect(result.current.saveError).toContain('The agent budget must be a number above 0');
    expect(result.current.saveErrorSection).toBe('guardrails');
    expect(sentBodies()).toHaveLength(0);

    act(() => result.current.setBudget('agentBudgetUsd', '1000'));
    await act(() => result.current.handleSave());
    expect(sentBodies()[0]?.budget).toEqual({
      limit_usd: 1000,
      reset_cadence: 'monthly',
      per_run_limit_usd: 4,
    });
  });

  it('keeps a cleared budget on and refuses it, and removes the budgets once both are off', async () => {
    detail.updateAgentType.mockReset().mockResolvedValue({ agentType: agent, error: null });
    const { result } = renderHook(() => useAgentConfiguration());

    act(() => result.current.setBudget('agentBudgetUsd', ''));
    expect(result.current.budgets.agentBudgetOn).toBe(true);
    expect(result.current.budgets.agentBudgetUsd).toBe('');
    await act(() => result.current.handleSave());
    expect(sentBodies()).toHaveLength(0);

    act(() => {
      result.current.setBudget('agentBudgetOn', false);
      result.current.setBudget('runBudgetOn', false);
    });
    expect(result.current.changes).toEqual(['the agent budget', 'the run budget']);
    await act(() => result.current.handleSave());
    expect(sentBodies()[0]?.budget).toEqual({ limit_usd: 0, per_run_limit_usd: 0 });
  });
});

describe('useAgentConfiguration capacity', () => {
  it('saves any whole number the API takes, and nothing else', async () => {
    detail.updateAgentType.mockReset().mockResolvedValue({ agentType: agent, error: null });
    detail.fetchAgentDetail.mockResolvedValue({ agentType: null, error: 'skip' });
    detail.previewEffectiveAccess.mockResolvedValue({ access: null, error: null });
    const { result } = renderHook(() => useAgentConfiguration());

    act(() => result.current.setMaxConcurrentRuns('5 runs'));
    await act(() => result.current.handleSave());
    expect(result.current.saveError).toBe('Capacity must be a whole number of at least 1.');
    expect(sentBodies()).toHaveLength(0);

    act(() => result.current.setMaxConcurrentRuns('80'));
    await act(() => result.current.handleSave());
    expect(result.current.saveError).toBeNull();
    expect(sentBodies()[0]?.max_concurrent_runs).toBe(80);
  });
});

describe('useAgentConfiguration repositories', () => {
  it('counts an empty selection as a change, and does not save it', async () => {
    detail.updateAgentType.mockReset().mockResolvedValue({ agentType: agent, error: null });
    detail.previewEffectiveAccess.mockResolvedValue({ access: null, error: null });
    const { result } = renderHook(() => useAgentConfiguration());
    act(() => result.current.setConnectors([{ ...result.current.connectors[0]!, resources: [] }]));
    expect(result.current.isDirty).toBe(true);
    await act(() => result.current.handleSave());
    expect(result.current.saveError).toMatch(/^Add a repository under /);
    expect(result.current.saveErrorSection).toBe('tools');
    expect(sentBodies()).toHaveLength(0);
  });
});

describe('useAgentConfiguration framework', () => {
  it('asks for a model of the new framework, and gives the saved one its model back', async () => {
    detail.updateAgentType.mockReset().mockResolvedValue({ agentType: agent, error: null });
    detail.fetchAgentDetail.mockResolvedValue({ agentType: null, error: 'skip' });
    detail.previewEffectiveAccess.mockResolvedValue({ access: null, error: null });
    const { result } = renderHook(() => useAgentConfiguration());
    await waitFor(() => expect(result.current.models).not.toHaveLength(0));

    act(() => result.current.setFramework('codex'));
    expect(result.current.modelId).toBe('');
    await act(() => result.current.handleSave());
    expect(result.current.saveError).toBe('Choose a model for Codex.');
    expect(result.current.saveErrorSection).toBe('behaviour');
    expect(sentBodies()).toHaveLength(0);

    act(() => result.current.setFramework(agent.frameworkKey as 'claude-code'));
    expect(result.current.modelId).toBe(agent.modelId);

    act(() => result.current.setFramework('codex'));
    act(() => result.current.setModelId('openai/gpt-5-codex'));
    await act(() => result.current.handleSave());
    expect(sentBodies()[0]).toMatchObject({ framework: 'codex', model_id: 'openai/gpt-5-codex' });
  });
});

describe('useAgentConfiguration held by the gate', () => {
  it('asks for a reason and sends it, and asks anew for another version', async () => {
    detail.updateAgentType
      .mockReset()
      .mockResolvedValue({ agentType: null, error: 'held', untried: '' });
    detail.fetchAgentDetail.mockResolvedValue({ agentType: null, error: 'skip' });
    detail.previewEffectiveAccess.mockResolvedValue({ access: null, error: null });
    const { result } = renderHook(() => useAgentConfiguration());

    act(() => result.current.setSystemPrompt('New'));
    await act(async () => expect(await result.current.handleSave()).toBe(false));
    expect(result.current.untried).toBe('');
    expect(result.current.saveError).toBeNull();
    act(() => result.current.setSystemPrompt('Newer'));
    expect(result.current.untried).toBeNull();
    act(() => result.current.setSystemPrompt('New'));

    act(() => result.current.setUntriedReason(' Urgent '));
    detail.updateAgentType.mockResolvedValue({ agentType: agent, error: null });
    await act(async () => expect(await result.current.handleSave()).toBe(true));
    const [first, second] = sentBodies();
    expect(first).not.toHaveProperty('untried_reason');
    expect(second?.untried_reason).toBe('Urgent');
    expect(result.current.untried).toBeNull();
  });
});

describe('useAgentConfiguration for an agent of a repository', () => {
  it('hands over the fields that changed, and saves nothing', async () => {
    detail.updateAgentType.mockReset();
    detail.previewEffectiveAccess.mockResolvedValue({ access: null, error: null });
    const propose = vi.fn();
    const { result } = renderHook(() => useAgentConfiguration(propose));

    act(() => result.current.setDescription('Reads every diff.'));
    let saved = true;
    await act(async () => {
      saved = await result.current.handleSave();
    });
    const change = propose.mock.calls[0]![0] as UpdateAgentTypeRequest;
    expect(change.description).toBe('Reads every diff.');
    // The form trims texts, which would change lines of the file that nobody touched.
    for (const untouched of ['name', 'system_prompt', 'model_id', 'guardrails', 'connectors']) {
      expect(change).not.toHaveProperty(untouched);
    }
    expect(saved).toBe(false);
    expect(detail.updateAgentType).not.toHaveBeenCalled();
    expect(result.current.isDirty).toBe(true);
  });
});
