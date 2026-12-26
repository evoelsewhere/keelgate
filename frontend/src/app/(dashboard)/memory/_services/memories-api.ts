// The browser's writes of memories through the BFF. Never throws.

import { ApiRoute } from '@keelgate/lib/routing/api-routes';
import { writeRequest, type WriteFailure } from '@keelgate/lib/write-request';
import type { Memory, MemoryChange, MemoryWrite } from '@keelgate/shared/api';

export const addMemory = (body: MemoryWrite) =>
  writeRequest<Memory>('POST', ApiRoute.memories.create(), body);

export const changeMemory = (id: string, body: MemoryChange) =>
  writeRequest<Memory>('PATCH', ApiRoute.memories.change(id), body);

/** The refusal's own sentence, without the kind of error the service puts before it. */
export function memoryFailure({ message }: WriteFailure): string {
  const rest = message.replace(/^(invalid memory|too many memories): /i, '');
  return rest.charAt(0).toUpperCase() + rest.slice(1);
}
