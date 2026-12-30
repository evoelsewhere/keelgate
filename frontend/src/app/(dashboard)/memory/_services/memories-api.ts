// The browser's writes of memories through the BFF. Never throws.

import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import { writeRequest, type WriteFailure } from '@keelgate/lib/write-request';
import type { DreamSettings, Memory, MemoryChange, MemoryWrite } from '@keelgate/shared/api';

export const addMemory = (body: MemoryWrite) =>
  writeRequest<Memory>('POST', ApiRoute.memories.create(), body);

export const changeMemory = (id: string, body: MemoryChange) =>
  writeRequest<Memory>('PATCH', ApiRoute.memories.change(id), body);

export const setDreams = (body: DreamSettings) =>
  writeRequest<undefined>('PUT', ApiRoute.memories.dreams(), body);

/** Whether somebody else changed the memory. A list that is full and a memory that is known are 409s too. */
export const isStale = ({ code }: WriteFailure): boolean => code === 'conflict';

/** Whether the memory is a proposal whose time to be accepted is over. */
export const isUndecided = ({ code }: WriteFailure): boolean => code === 'memory_undecided';

/** The refusal's own sentence, without the kind of error the service puts before it. */
export function memoryFailure({ message }: WriteFailure): string {
  const rest = message.replace(/^(invalid memory|too many memories): /i, '');
  return rest.charAt(0).toUpperCase() + rest.slice(1);
}
