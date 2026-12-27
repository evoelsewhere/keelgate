import type { MockRequest, MockRoutes } from '@keelgate/storybook/mock-api';
import type {
  TriggerDelivery,
  TriggerDeliverySender,
  TriggerRoutingDecision,
  TriggerUpdateRequest,
} from '@keelgate/shared/api';
import { DATADOG_TEMPLATE } from './trigger-wizard/datadog-template';
import { deliveryDotStatus } from '../_types';
import type { DeliveryRoutingRow, DeliveryRow } from '../_types';
import {
  ALERT_FIELDS,
  CHAT_FIELDS,
  DELIVERIES,
  EVENT_TYPES_BY_PROVIDER,
  GITHUB_EVENT_TYPES,
  modelCatalog,
  PULL_REQUEST_FIELDS,
  routingCandidates,
  SCHEDULE_PREVIEW,
  SOURCES,
} from './triggers-mock-data';

/** The path segment after `after`, e.g. the provider in `/api/trigger-providers/slack/fields`. */
function segmentAfter(req: MockRequest, after: string): string {
  const parts = req.url.pathname.split('/');
  return parts[parts.indexOf(after) + 1] ?? '';
}

/** Each provider answers with its own catalog, so chat and webhook kinds each see their own. */
function providerEventTypes(provider: string) {
  return { data: EVENT_TYPES_BY_PROVIDER[provider] ?? GITHUB_EVENT_TYPES };
}

/** The sender as the API sends it: a matched person by name, an unmatched account by its own. */
function toWireSender(s: NonNullable<DeliveryRow['sender']>): TriggerDeliverySender {
  const external_id = `U0${(s.name ?? 'anon').length.toString(16).toUpperCase()}7K2Q`;
  return s.matched && s.userId !== null
    ? { external_id, user_id: s.userId, user_name: s.name ?? undefined, match: 'link' }
    : { external_id, ...(s.name !== null && { name: s.name }), match: 'none' };
}

function toWireRouting(d: DeliveryRoutingRow): TriggerRoutingDecision {
  return {
    outcome: d.outcome,
    ...(d.router !== undefined && { router: d.router }),
    ...(d.preset !== undefined && { preset: d.preset }),
    ...(d.candidates !== undefined && {
      candidates: d.candidates.map((c) => ({
        agent_type_id: c.agentTypeId,
        chosen: c.chosen,
        ...(c.probability !== null && { probability: c.probability }),
        ...(c.level !== null && { level: c.level }),
        ...(c.reason !== null && { reason: c.reason }),
        ...(c.status !== null && { status: c.status }),
        ...(c.runId !== null && { run_id: c.runId }),
        ...(c.error !== null && { error: c.error }),
      })),
    }),
    key_matched: d.keyMatched,
    join_key: d.joinKey,
    model: d.model,
    agent_type_id: d.agentTypeId,
    probability: d.probability,
    threshold: d.threshold,
    scores: {
      agents: Object.fromEntries(d.agentScores.map((s) => [s.agentTypeId, s.probability])),
    },
    fallback_reason: d.fallbackReason,
    error: d.error,
  };
}

/** A delivery as the API returns it, from the row the stories already hold. */
function toWireDelivery(d: DeliveryRow): TriggerDelivery {
  return {
    id: d.id,
    tenant_id: 'tnt_acme',
    kind: d.kind,
    ...(d.sourceId !== '' && { source_id: d.sourceId }),
    ...(d.triggerId !== null && { trigger_id: d.triggerId }),
    ...(d.triggerName !== null && { trigger_name: d.triggerName }),
    ...(d.eventType !== '' && { event_type: d.eventType }),
    status: d.status,
    ...(d.runId !== null && { run_id: d.runId }),
    ...(d.error !== null && { error: d.error }),
    ...(d.payloadExcerpt !== null && { payload_excerpt: d.payloadExcerpt }),
    ...(d.payloadBytes !== null && { payload_bytes: d.payloadBytes }),
    payload_purged: d.payloadPurged,
    ...(d.reason !== null && { reason: d.reason }),
    ...(d.firedBy !== null && { fired_by: d.firedBy }),
    ...(d.scheduledAt !== null && { scheduled_at: d.scheduledAt }),
    ...(d.sender !== null && { sender: toWireSender(d.sender) }),
    received_at: d.receivedAt,
    runs: d.runs.map((r, i) => ({
      id: `${d.id}_run${i}`,
      delivery_id: d.id,
      trigger_id: r.triggerId,
      ...(r.triggerName !== null && { trigger_name: r.triggerName }),
      ...(r.runId !== null && { run_id: r.runId }),
      status: r.status,
      ...(r.error !== null && { error: r.error }),
      ...(r.routing !== undefined && { routing: toWireRouting(r.routing) }),
      ...(r.supersededBy !== undefined && { superseded_by: r.supersededBy }),
      created_at: r.createdAt ?? d.receivedAt,
    })),
    coalesce_keys: d.coalesceKeys.map((c) => ({
      trigger_id: c.triggerId,
      ...(c.key !== null && { key: c.key }),
      key_too_long: c.keyTooLong,
    })),
  };
}

/** The trigger status each outcome counts under, as the API groups them. */
const TRIGGER_STATUS: Record<string, string> = {
  dispatched: 'started',
  joined: 'started',
  sent: 'started',
  repeated: 'skipped',
  no_work: 'skipped',
  alert_over: 'skipped',
  denied: 'failed',
  dropped: 'failed',
  unrouted: 'skipped',
  paused: 'skipped',
};

/**
 * Whether a status (a trigger's own outcome, else the delivery's) passes a `status` filter: a
 * trigger status when scoped to a trigger, else a delivery status.
 */
function inStatus(filter: string, status: string, scoped: boolean): boolean {
  if (!scoped)
    return filter === 'failed' ? deliveryDotStatus(status) === 'error' : status === filter;
  return (TRIGGER_STATUS[status] ?? status) === filter;
}

/**
 * `GET /api/trigger-deliveries` over some deliveries, the way the API answers it: newest first,
 * narrowed by `trigger_id` (every delivery that reached it), `status` and `received_after`, paged
 * by `cursor`.
 */
export function deliveryRoutes(rows: DeliveryRow[]): MockRoutes {
  return {
    'GET /api/trigger-deliveries': (req: MockRequest) => {
      const q = req.url.searchParams;
      const triggerId = q.get('trigger_id');
      const status = q.get('status');
      // The story's viewer is Dev Operator, so `me` is their id.
      const senderUser = q.get('sender_user') === 'me' ? 'usr_42b7e9' : q.get('sender_user');
      const after = Date.parse(q.get('received_after') ?? '');
      const offset = Number(q.get('cursor') ?? 0);
      const limit = Number(q.get('limit')) || 100;
      const matching = rows
        .filter(
          (d) =>
            triggerId === null ||
            d.triggerId === triggerId ||
            d.runs.some((r) => r.triggerId === triggerId),
        )
        .filter((d) => senderUser === null || d.sender?.userId === senderUser)
        .filter((d) => Number.isNaN(after) || Date.parse(d.receivedAt) >= after)
        .filter((d) => {
          if (status === null) return true;
          const own = d.runs.find((r) => r.triggerId === triggerId)?.status;
          return inStatus(status, own ?? d.status, triggerId !== null);
        })
        .sort((a, b) => Date.parse(b.receivedAt) - Date.parse(a.receivedAt));
      const next = offset + limit < matching.length ? String(offset + limit) : undefined;
      return {
        data: {
          deliveries: matching.slice(offset, offset + limit).map(toWireDelivery),
          ...(next !== undefined && { next_cursor: next }),
        },
      };
    },
  };
}

/** The Slack integration a message can be posted with. */
const SLACK_INTEGRATION = {
  name: 'team-slack',
  provider: 'slack',
  display_name: 'Example Team',
  connection: 'team-slack',
};

/** The client-side calls the modal and the wizard make while open. */
export const catalogRoutes: MockRoutes = {
  ...deliveryRoutes(DELIVERIES),
  'GET /api/integrations': {
    data: { integrations: [SLACK_INTEGRATION], next_cursor: null, api_authoring: true },
  },
  'GET /api/triggers/event-types': {
    data: ['agents.run.failed.v1', 'agents.run.idle.v1', 'inference.budget.exceeded.v1'],
  },
  'GET /api/triggers/routing/candidates': { data: routingCandidates(4) },
  'GET /api/models': { data: modelCatalog(true) },
  'GET /api/trigger-retention': { data: { payload_days: 30, is_default: true } },
  'GET /api/trigger-sources/:id/event-types': (req: MockRequest) => {
    const id = segmentAfter(req, 'trigger-sources');
    return providerEventTypes(SOURCES.find((s) => s.id === id)?.provider ?? 'github');
  },
  'GET /api/trigger-providers/templates': { data: [DATADOG_TEMPLATE] },
  'GET /api/trigger-sources/:id': (req: MockRequest) => ({
    data: { id: segmentAfter(req, 'trigger-sources'), accepted_count: 0, rejection_count: 0 },
  }),
  'GET /api/trigger-providers/:provider/event-types': (req: MockRequest) =>
    providerEventTypes(segmentAfter(req, 'trigger-providers')),
  'GET /api/trigger-providers/:provider/fields': (req: MockRequest) => {
    const provider = segmentAfter(req, 'trigger-providers');
    const category = EVENT_TYPES_BY_PROVIDER[provider]?.category;
    const fields =
      category === 'chat' ? CHAT_FIELDS : category === 'alert' ? ALERT_FIELDS : PULL_REQUEST_FIELDS;
    // A generic source has only the meta fields.
    return {
      data: {
        fields: provider === 'generic' ? fields.filter((f) => f.path.startsWith('meta.')) : fields,
      },
    };
  },
  'POST /api/triggers/schedule-preview': { data: SCHEDULE_PREVIEW },
  'PATCH /api/triggers/:id': (req: MockRequest) => {
    const { message } = req.body as TriggerUpdateRequest;
    return {
      data: {
        id: segmentAfter(req, 'triggers'),
        ...(message?.channel === 'webhook' && {
          message: {
            channel: 'webhook',
            url_host: 'hooks.example.com',
            signing_key: 'example-key',
          },
        }),
      },
    };
  },
  'POST /api/triggers': (req: MockRequest) => ({
    data: { id: 'trg_created01', ...(req.body as object) },
  }),
  'POST /api/trigger-sources': (req: MockRequest) => {
    const body = req.body as { name: string; provider: string };
    return {
      data: {
        id: 'src_created01',
        name: body.name,
        provider: body.provider,
        category: 'webhook',
        enabled: true,
        webhook_path: '/api/v1/webhooks/src_created01',
        secret: 'whsec_9f2c41d8e7a0b3',
      },
    };
  },
  'PATCH /api/trigger-sources/:id': (req: MockRequest) => ({
    data: { id: segmentAfter(req, 'trigger-sources'), webhook_path: '/x' },
  }),
};
