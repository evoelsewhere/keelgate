/**
 * @tier 3 · triggers-scoped. The alert source: a monitoring tool that sends the
 * alert document itself. It is verified as a generic source is, and the document
 * says the rest, so it takes no event type location and no attribution.
 */

import { EMPTY_ATTRIBUTION, GENERIC_PROVIDER, type GenericSourceDraft } from './generic-source';

/** The provider id of an alert source. */
export const ALERT_PROVIDER = 'alert';

/** The event type of an alert that fires. A trigger on it can follow the alert to its end. */
export const ALERT_FIRING = 'alert.firing';

/** The key the messages of one alert share, and the only one a trigger that follows alerts coalesces by. */
export const ALERT_KEY_TEMPLATE = '{{ alert.key }}';

/** Whether a new source of the provider is set up with the generic verification settings. */
export function takesVerification(provider: string): boolean {
  return provider === GENERIC_PROVIDER || provider === ALERT_PROVIDER;
}

/** The draft an alert source is created from: what the document says is left out. */
export function alertDraftOf(draft: GenericSourceDraft): GenericSourceDraft {
  return { ...draft, eventLocation: 'none', eventKey: '', attribution: EMPTY_ATTRIBUTION };
}

/** The body a tool sends to an alert source, for its owner to copy. Mirrors schemas/alert.json. */
export const ALERT_DOCUMENT_EXAMPLE = JSON.stringify(
  {
    alert: {
      status: 'firing',
      key: 'checkout-latency',
      title: 'Checkout is slow',
      severity: 'high',
      text: 'p95 is 4.2 s, over the limit of 1 s',
      resource: 'checkout',
      url: 'https://monitoring.example.com/alerts/17',
      started_at: '2026-12-27T10:01:00Z',
      tool: 'datadog',
    },
  },
  null,
  2,
);
