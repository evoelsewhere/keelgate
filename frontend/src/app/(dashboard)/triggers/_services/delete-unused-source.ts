/** @tier 3 — triggers-owned. Deleting a source without leaving a trigger dead. */

import { deleteSource, listTriggers } from './triggers-api';

/**
 * Deletes a source no trigger listens on. The API also deletes a source that is
 * in use and leaves its triggers unable to fire, so the triggers are read again
 * here: the list on screen may be old.
 */
export async function deleteUnusedSource(id: string): Promise<{ error: string | null }> {
  const { triggers, error } = await listTriggers();
  if (error !== null) return { error };
  const names = triggers.filter((t) => t.source_id === id).map((t) => t.name);
  if (names.length > 0) {
    return { error: `The source is in use by ${names.join(', ')}. Delete those triggers first.` };
  }
  return deleteSource(id);
}
