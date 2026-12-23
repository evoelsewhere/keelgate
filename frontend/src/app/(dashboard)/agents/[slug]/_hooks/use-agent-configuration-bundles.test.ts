/** Unit tests for the Configure save's bundle rule: `bundles` is sent only when it changed. */
import { describe, expect, it, vi } from 'vitest';
import { act, renderHook } from '@testing-library/react';
import type { UpdateAgentTypeRequest } from '@keelgate/shared/api';
import { CODE_REVIEWER } from '../../_components/agents-mock-data';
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
    fetchModels: empty,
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
