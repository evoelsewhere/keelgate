'use client';

/**
 * @tier 3 — triggers-owned, with two feature-area consumers: the Triggers page
 * and the agent detail page (`agents/[slug]/_components/agent-triggers-tab.tsx`).
 * Stays Tier 3 deliberately: the hook is glue between the modal and the
 * triggers API, and moves with both.
 *
 * The mutation callbacks behind every trigger surface: fire, toggle, safety,
 * edit, rotate, redeliver, delete. Owned here once so the platform Triggers
 * page and the agent page drive the same modal with the same behaviour,
 * differing only in how they refresh and where they put a page-level notice.
 */

import { useCallback, useState } from 'react';
import {
  deleteTrigger,
  fireTrigger,
  redeliverDelivery,
  updateSource,
  updateTrigger,
} from '../_services/triggers-api';
import { deleteUnusedSource } from '../_services/delete-unused-source';
import { toTriggerUpdateRequest } from '../_types';
import type { DeliveryRow, SourceRow, TriggerRow } from '../_types';
import type { TriggerMessageRequest } from '@keelgate/shared/api';
import type { GenericAttribution } from '../_lib/generic-source';
import type { TriggerEditPatch } from './trigger-detail-modal';

export interface TriggerNotice {
  ok: boolean;
  message: string;
}

export interface TriggerActionsOptions {
  /** Reloads the lists after a successful mutation. */
  refresh: () => void;
  /** Receives failures and the queued-fire confirmation; null when an action starts over. */
  notify: (notice: TriggerNotice | null) => void;
}

/**
 * Everything a trigger surface can do to a trigger, wired to the shared API
 * client. The delete confirmation's state lives here too, so a caller mounts
 * the details modal and the dialog without re-deriving any of it.
 */
export function useTriggerActions({ refresh, notify }: TriggerActionsOptions) {
  /** Trigger awaiting delete confirmation. */
  const [deleteCandidate, setDeleteCandidate] = useState<TriggerRow | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [deleteError, setDeleteError] = useState<string | null>(null);

  /** Queues a run of a manual trigger, resolving with the error or null. */
  const fireManualTrigger = useCallback(
    async (row: TriggerRow, variables?: Record<string, string>): Promise<string | null> => {
      notify(null);
      const result = await fireTrigger(row.id, variables);
      if (result.error !== null) {
        notify({ ok: false, message: `${row.name}: ${result.error}` });
        return result.error;
      }
      // The fire is durably queued and the run starts moments later, so there
      // is no run to name yet. Reporting one here would mean starting the run
      // before acknowledging, which is what loses fires on a restart.
      notify({ ok: true, message: `${row.name}: queued. The run starts shortly.` });
      // The delivery exists now; refresh so the Deliveries surfaces show it.
      refresh();
      return null;
    },
    [refresh, notify],
  );

  /**
   * Rotates a webhook trigger's source secret; the modal shows it once. A
   * secret the sender issued comes in as `signingSecret` and is never returned,
   * so success resolves with an empty string.
   */
  const rotateSecret = useCallback(
    async (row: TriggerRow, signingSecret?: string): Promise<string | null> => {
      notify(null);
      const result = await updateSource(row.sourceId, {
        rotate_secret: true,
        ...(signingSecret !== undefined && { signing_secret: signingSecret }),
      });
      if (result.error || (signingSecret === undefined && !result.source?.secret)) {
        notify({
          ok: false,
          message: `${row.name}: ${result.error ?? 'rotation returned no secret'}`,
        });
        return null;
      }
      // The rotation changed the source, so the page reads it again.
      refresh();
      return result.source?.secret ?? '';
    },
    [refresh, notify],
  );

  /** Replaces a generic source's attribution, resolving with the error or null. `{}` removes it. */
  const saveAttribution = useCallback(
    async (row: TriggerRow, attribution: GenericAttribution): Promise<string | null> => {
      const result = await updateSource(row.sourceId, { attribution });
      if (result.error) return result.error;
      refresh();
      return null;
    },
    [refresh],
  );

  /** Turns a trigger on or off, resolving with whether that was saved. */
  const toggleTrigger = useCallback(
    async (row: TriggerRow, enabled: boolean): Promise<boolean> => {
      notify(null);
      const result = await updateTrigger(row.id, toTriggerUpdateRequest({ enabled }));
      if (result.error) {
        notify({ ok: false, message: `${row.name}: ${result.error}` });
        return false;
      }
      refresh();
      return true;
    },
    [refresh, notify],
  );

  /**
   * Persists a correction made in the modal.
   *
   * This resolves with the failure rather than
   * raising a page-level notice: the modal keeps the edit on screen next to
   * the reason, so nothing typed is lost to a rejected save.
   */
  const saveTriggerEdit = useCallback(
    async (row: TriggerRow, patch: TriggerEditPatch): Promise<string | null> => {
      const result = await updateTrigger(row.id, toTriggerUpdateRequest(patch));
      if (result.error) return result.error;
      refresh();
      return null;
    },
    [refresh],
  );

  /** Replaces where a message goes. A new web address answers with its signing key, told once. */
  const saveMessage = useCallback(
    async (
      row: TriggerRow,
      message: TriggerMessageRequest,
    ): Promise<{ error: string | null; signingKey?: string }> => {
      const result = await updateTrigger(row.id, toTriggerUpdateRequest({ message }));
      if (result.error) return { error: result.error };
      refresh();
      return { error: null, signingKey: result.trigger?.message?.signing_key };
    },
    [refresh],
  );

  /**
   * Replays a delivery, for one trigger alone when the button stood on its outcome.
   *
   * The refresh follows the call so the new arrival shows up in the list; the
   * result is handed back to the caller, which reports it beside the delivery
   * rather than as a page-level notice.
   */
  const redeliver = useCallback(
    async (
      row: DeliveryRow,
      triggerId?: string,
    ): Promise<{ deliveryId: string | null; error: string | null }> => {
      const result = await redeliverDelivery(row.id, triggerId);
      if (result.error === null) refresh();
      return result;
    },
    [refresh],
  );

  /** Deletes the candidate and, when the dialog asked for it, the source it leaves unused. */
  const confirmDelete = useCallback(
    async (source?: SourceRow) => {
      if (!deleteCandidate) return;
      setDeleting(true);
      setDeleteError(null);
      const result = await deleteTrigger(deleteCandidate.id);
      if (result.error) {
        setDeleting(false);
        setDeleteError(result.error);
        return;
      }
      if (source !== undefined) {
        const removed = await deleteUnusedSource(source.id);
        // The trigger is gone either way, so the dialog closes and the page says what stayed.
        if (removed.error) {
          notify({
            ok: false,
            message: `The trigger was deleted, but the source ${source.name} was not: ${removed.error}`,
          });
        }
      }
      setDeleting(false);
      setDeleteCandidate(null);
      refresh();
    },
    [deleteCandidate, refresh, notify],
  );

  const closeDeleteDialog = useCallback(() => {
    setDeleteCandidate(null);
    setDeleteError(null);
  }, []);

  return {
    fireManualTrigger,
    rotateSecret,
    saveAttribution,
    toggleTrigger,
    saveTriggerEdit,
    saveMessage,
    redeliver,
    deleteCandidate,
    setDeleteCandidate,
    deleting,
    deleteError,
    confirmDelete,
    closeDeleteDialog,
  };
}
