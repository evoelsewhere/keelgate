/** The memory routes of keelgate-agents. Server-side only. */
import 'server-only';

import { agentsRequest } from '@keelgate/server/agents-write';
import { segment } from '@keelgate/server/path-segment';
import type {
  DreamSettings,
  DreamsResponse,
  Memory,
  MemoryChange,
  MemoryListResponse,
  MemoryRepositoriesResponse,
  MemoryWrite,
  RunMemoriesResponse,
  WaitingMemoriesResponse,
} from '@keelgate/shared/api';

const MEMORIES = '/api/v1/memories';

/** The memories of one owner. `owner` holds its `agent_type_id` or its `repository`. */
export const listMemories = (accessToken: string, owner: URLSearchParams) =>
  agentsRequest<MemoryListResponse>(`${MEMORIES}?${owner}`, accessToken);

export const listMemoryRepositories = (accessToken: string) =>
  agentsRequest<MemoryRepositoriesResponse>(`${MEMORIES}/repositories`, accessToken);

export const listWaitingMemories = (accessToken: string) =>
  agentsRequest<WaitingMemoriesResponse>(`${MEMORIES}/waiting`, accessToken);

export const createMemory = (accessToken: string, body: MemoryWrite) =>
  agentsRequest<Memory>(MEMORIES, accessToken, { method: 'POST', body });

export const changeMemory = (accessToken: string, id: string, body: MemoryChange) =>
  agentsRequest<Memory>(`${MEMORIES}/${segment(id)}`, accessToken, { method: 'PATCH', body });

export const runMemories = (accessToken: string, runId: string) =>
  agentsRequest<RunMemoriesResponse>(`/api/v1/runs/${segment(runId)}/memories`, accessToken);

export const readDreams = (accessToken: string) =>
  agentsRequest<DreamsResponse>(`${MEMORIES}/dreams`, accessToken);

export const setDreams = (accessToken: string, body: DreamSettings) =>
  agentsRequest<void>(`${MEMORIES}/dreams`, accessToken, { method: 'PUT', body });
