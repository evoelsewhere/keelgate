// What a delivery is called and what came of it, in words. One place, so the
// Deliveries tab, the agent page and the delivery's own dialog agree.

import { failureSummary } from './index';
import type { DeliveryRow } from './index';

const capitalise = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);

/** A delivery's status in words: "Started" for dispatched, as a trigger's own list says it. */
export function deliveryStatusLabel(status: string): string {
  if (status === 'over_limit') return 'Over limit';
  if (status === 'no_work') return 'No work';
  if (status === 'alert_over') return 'Alert over';
  return status === 'dispatched' ? 'Started' : capitalise(status);
}

export interface DeliveryResult {
  text: string;
  /** The one run it started, when the text names it. */
  runId?: string;
  /** The whole of what `text` shortens, for a tooltip. */
  title?: string;
}

/** Why a delivery that carries no run, error or reason ended as it did. */
function statusReason(d: DeliveryRow): string {
  switch (d.status) {
    case 'dispatched':
      return d.runs.some((r) => r.status === 'sent') ? 'Message sent' : '—';
    case 'skipped': {
      const outcomes = d.runs.map((r) => r.status);
      if (outcomes.includes('paused')) return 'The trigger was paused';
      if (d.runs.some((r) => r.routing?.outcome === 'no_work')) return 'No work asked for';
      if (outcomes.includes('repeated')) return 'Already said within the hour';
      if (outcomes.includes('unrouted')) return 'No agent was chosen';
      if (outcomes.includes('alert_over')) return 'The alert was over';
      if (outcomes.includes('filtered')) return 'Filtered out';
      return 'No trigger was listening';
    }
    case 'verified':
      return 'Waiting to be matched';
    case 'duplicate':
      return 'Already handled';
    case 'missed':
      return 'Not run when due';
    case 'failed':
      return 'No run started';
    default:
      return '—';
  }
}

/**
 * Whether the limit of its ticket or of its factory held a delivery back, so that it started nothing. `d` is a delivery,
 * or one trigger's part of it.
 */
export function heldByLimit(d: Pick<DeliveryRow, 'status' | 'runs'>): boolean {
  return (
    d.status === 'over_limit' ||
    (d.status === 'skipped' && d.runs.some((r) => r.status === 'over_limit'))
  );
}

/** Which limit it was. The error names it, behind the step that failed. */
function limitReached(error: string | null): string {
  const which = error?.match(/\b(ticket|factory) limit reached\b/)?.[1];
  return which ? `${capitalise(which)} limit reached` : 'Over a limit';
}

/** What came of a delivery. Never the payload: that is read on the delivery itself. */
export function deliveryResult(d: DeliveryRow): DeliveryResult {
  // The run that was checked is deleted, so it is not linked.
  if (d.status === 'no_work' || (d.runs.length > 0 && d.runs.every((r) => r.status === 'no_work')))
    return { text: 'Checked, no work' };
  if (d.runs.length > 1 && d.runs.every((r) => r.status === 'sent'))
    return { text: `${d.runs.length} messages sent` };
  if (d.runs.length > 1) return { text: `${d.runs.length} runs` };
  if (d.runId !== null) return { text: d.runId.slice(0, 8), runId: d.runId };
  const reason = d.error ?? d.reason;
  if (heldByLimit(d)) {
    return { text: limitReached(reason), ...(reason && { title: failureSummary(reason) }) };
  }
  if (reason !== null && reason !== '') {
    return { text: capitalise(failureSummary(reason)), title: reason };
  }
  return { text: statusReason(d) };
}

/**
 * What arrived from where, as a dialog's title. A schedule and a manual fire have
 * no source, so the trigger names them.
 */
export function deliverySourceTitle(d: DeliveryRow, sourceName?: (id: string) => string): string {
  const trigger = d.triggerName;
  if (d.kind === 'scheduled') return trigger === null ? 'Schedule' : `${trigger}, schedule`;
  if (d.kind === 'manual') return trigger === null ? 'Manual fire' : `${trigger}, manual fire`;
  const event = d.eventType || d.kind;
  return sourceName !== undefined && d.sourceId !== ''
    ? `${event} from ${sourceName(d.sourceId)}`
    : event;
}
