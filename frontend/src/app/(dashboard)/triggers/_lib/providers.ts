/**
 * @tier 3 · triggers-scoped. How each source provider is shown, and which
 * providers the wizard creates a source for. GitHub, Slack, Plane, GitLab and
 * Atlassian sources come from a declared Integration.
 */

import type { IconName } from '@keelgate/hades';
import type { ListeningCategory, SourceCategory } from '../_types';
import { ALERT_PROVIDER } from './alert-source';
import { GENERIC_PROVIDER } from './generic-source';

const SLACK_PROVIDER = 'slack';

/** Each provider's display name and mark. A provider the wizard creates sources for also has its card's description. */
export const PROVIDERS: {
  id: string;
  name: string;
  description?: string;
  icon?: IconName;
  /** The group a new source's card is listed in. */
  category?: SourceCategory;
}[] = [
  {
    id: 'github',
    name: 'GitHub',
    description: 'Repository and organisation webhooks, verified by HMAC signature.',
    icon: 'github',
  },
  {
    id: 'alertmanager',
    name: 'Prometheus Alertmanager',
    description: 'Alert notifications, verified by bearer token.',
    icon: 'bell',
    category: 'alert',
  },
  {
    id: ALERT_PROVIDER,
    name: 'Alert webhook',
    description: 'A monitoring tool whose payload you can write, such as Datadog or Grafana.',
    icon: 'bell',
    category: 'alert',
  },
  {
    id: GENERIC_PROVIDER,
    name: 'Generic webhook',
    description:
      'Any system that sends webhooks with a token, basic auth, HMAC-SHA256 or Standard Webhooks.',
    icon: 'webhook',
    category: 'webhook',
  },
  {
    id: SLACK_PROVIDER,
    name: 'Slack',
    description: 'Mentions and direct messages to a Slack app, verified by its signing secret.',
    icon: 'slack',
  },
  {
    id: 'plane',
    name: 'Plane',
    icon: 'plane',
  },
  {
    id: 'gitlab',
    name: 'GitLab',
    icon: 'gitlab',
  },
  {
    id: 'atlassian',
    name: 'Atlassian',
    // An Atlassian site shows Jira's mark, its only product with events.
    icon: 'jira',
  },
];

/** The providers the wizard creates a source for. */
export const NEW_SOURCE_PROVIDERS = PROVIDERS.filter(
  (p) => p.id === 'alertmanager' || p.id === ALERT_PROVIDER || p.id === GENERIC_PROVIDER,
);

/**
 * The groups of sources a webhook trigger can listen on, in the order they are
 * listed. Alert tools come apart: they all fill the same alert fields.
 */
export const WEBHOOK_GROUPS: { category: SourceCategory; title: string }[] = [
  { category: 'alert', title: 'Alert tools' },
  { category: 'webhook', title: 'Other sources' },
];

/** An example of sender ids, per kind of trigger, for the sender restriction field. */
export const SENDER_ID_EXAMPLE: Record<ListeningCategory, string> = {
  webhook: 'octocat, hubot',
  chat: 'U012AB3CD, U045EF6GH',
};

/** A provider's display name; an unknown provider shows its id. */
export function providerName(id: string): string {
  return PROVIDERS.find((p) => p.id === id)?.name ?? id;
}
