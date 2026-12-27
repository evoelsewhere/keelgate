/**
 * @tier 3 — triggers-owned, with two feature-area consumers: the Triggers page
 * (`triggers/_components/triggers-page.tsx`) and the agent detail page
 * (`agents/[slug]/_components/agent-triggers-tab.tsx`), which imports it across
 * feature areas. Deliberately left here beside the wizard it executes rather
 * than promoted to `src/components/`: the two move together, and splitting the
 * draft type from the call that consumes it would buy nothing.
 *
 * Executes a wizard draft against the API.
 *
 * Shared by the platform Triggers page and the agent detail page so a trigger
 * created from either surface is created the same way. Kept out of both
 * components because the ordering matters: the source has to exist before the
 * trigger that names it, and a failure between the two leaves a real source
 * behind that the retry can reuse, or replace when its settings changed.
 */

import { createSource, createTrigger } from './triggers-api';
import { deleteUnusedSource } from './delete-unused-source';
import { endpointFor } from '../_lib/endpoints';
import { toCoalesceRequest, toRoutingRequest, toScheduleConfigRequest } from '../_types';
import type { TriggerCreateResult, TriggerDraft } from '../_components/trigger-wizard';

export interface CreateFromWizardOptions {
  /** Public base for webhook endpoints, e.g. "api.example.com". */
  ingestHost: string;
}

export async function createFromWizardDraft(
  draft: TriggerDraft,
  { ingestHost }: CreateFromWizardOptions,
): Promise<TriggerCreateResult> {
  let sourceId: string | undefined;
  let secret: string | undefined;
  let removedSource: string | undefined;

  if (draft.kind === 'webhook') {
    if (draft.source === undefined) return { ok: false, error: 'Choose a source.' };
    if ('existingId' in draft.source) {
      sourceId = draft.source.existingId;
    } else {
      const { newName, provider, config, signingSecret, replaces } = draft.source;
      if (replaces !== undefined) {
        const removed = await deleteUnusedSource(replaces);
        if (removed.error !== null) {
          return {
            ok: false,
            error: `The source ${newName} exists already with other settings and could not be replaced: ${removed.error}`,
          };
        }
        removedSource = replaces;
      }
      const made = await createSource({
        name: newName,
        provider,
        ...(config !== undefined && { config }),
        ...(signingSecret !== undefined && { signing_secret: signingSecret }),
      });
      if (made.error !== null || made.source === null) {
        return {
          ok: false,
          error: made.error ?? 'Failed to create the source.',
          ...(removedSource !== undefined && { removedSource }),
        };
      }
      sourceId = made.source.id;
      secret = made.source.secret;
    }
  }

  const made = await createTrigger({
    kind: draft.kind,
    name: draft.name,
    ...(draft.targetKind === 'routed' && draft.routing !== undefined
      ? { target_kind: 'routed' as const, routing: toRoutingRequest(draft.routing) }
      : draft.message !== undefined
        ? {
            target_kind: 'message' as const,
            message: draft.message,
            ...(draft.factoryId && { factory_id: draft.factoryId }),
          }
        : { agent_type_id: draft.agentTypeId }),
    prompt_template: draft.promptTemplate,
    ...(sourceId !== undefined && { source_id: sourceId }),
    ...((draft.kind === 'webhook' || draft.kind === 'event') && {
      event_type: draft.eventType ?? '',
    }),
    ...(draft.ignoreOwnRuns !== undefined && { ignore_own_runs: draft.ignoreOwnRuns }),
    ...(draft.matchCondition !== undefined && { match_condition: draft.matchCondition }),
    ...(draft.matchContains !== undefined && { match_contains: draft.matchContains }),
    ...(draft.senderRestriction !== undefined && {
      sender_restriction: draft.senderRestriction,
    }),
    ...(draft.kind === 'webhook' &&
      draft.coalesce !== undefined && { coalesce: toCoalesceRequest(draft.coalesce) }),
    ...(draft.alertOver !== undefined && { alert_over: draft.alertOver }),
    ...(draft.schedule !== undefined && {
      schedule_config: toScheduleConfigRequest(draft.schedule),
    }),
    ...(draft.manualInputs !== undefined && {
      manual_config: {
        inputs: draft.manualInputs.map((f) => ({
          name: f.name,
          label: f.label,
          type: f.type,
          required: f.required,
          ...(f.choices !== undefined && { choices: f.choices }),
        })),
      },
    }),
    max_parallel: draft.maxParallel,
    overflow: draft.overflow,
    ...(draft.maxQueueDepth !== undefined && { max_queue_depth: draft.maxQueueDepth }),
    timeout_seconds: draft.timeoutSeconds,
    dedupe_enabled: draft.dedupeEnabled,
    autopause_enabled: draft.autopauseEnabled,
    run_again_on_loss: draft.runAgainOnLoss,
    ...(draft.idleTimeoutSecs !== undefined && { idle_timeout_secs: draft.idleTimeoutSecs }),
  });
  if (made.error !== null || made.trigger === null) {
    const error = made.error ?? 'Failed to create the trigger.';
    // A just-created source outlives the failure: the wizard's retry reuses it.
    if (draft.source !== undefined && 'newName' in draft.source && sourceId !== undefined) {
      const { newName: name, provider } = draft.source;
      return {
        ok: false,
        error,
        createdSource: { id: sourceId, name, provider, secret },
        ...(removedSource !== undefined && { removedSource }),
      };
    }
    return { ok: false, error };
  }

  return {
    ok: true,
    triggerId: made.trigger.id,
    ...(made.trigger.message?.signing_key !== undefined && {
      signingKey: made.trigger.message.signing_key,
    }),
    ...(sourceId !== undefined && {
      sourceId,
      endpoint: endpointFor(ingestHost, sourceId),
    }),
    ...(secret !== undefined && { secret }),
  };
}
