import type { ConnectionItem } from '@keelgate/shared/console-items';
import type { ConnectionRow } from '../_types';

const GITHUB_ACTIONS = [
  'metadata:read',
  'contents:read',
  'contents:write',
  'workflows:write',
  'issues:read',
  'issues:write',
  'pulls:read',
  'pulls:write',
  'ci:read',
  'ci:write',
  'deployments:read',
  'deployments:write',
  'security:read',
  'security:write',
  'secrets:read',
  'secrets:write',
  'admin:read',
  'admin:write',
  'members:read',
  'members:write',
  'org_projects:read',
  'org_projects:write',
];

/** A realistic catalog: a few adapters, one connection with no actions and one nobody attaches. */
export const MOCK_CONNECTIONS: ConnectionRow[] = [
  {
    // The connection the GitHub Integration github-example-org projects.
    name: 'github-example-org',
    adapter: 'github_app',
    integration: 'github-example-org',
    actions: GITHUB_ACTIONS,
    usedBy: [
      { slug: 'code-reviewer', name: 'Code Reviewer' },
      { slug: 'coder', name: 'Coder' },
      { slug: 'security-reviewer', name: 'Security Reviewer' },
    ],
  },
  {
    name: 'linear-product',
    adapter: 'apikey',
    actions: ['issue:read', 'issue:write', 'project:read', 'comment:write'],
    usedBy: [{ slug: 'issue-triager', name: 'Issue Triager' }],
  },
  {
    name: 'google-workspace',
    adapter: 'apikey',
    actions: ['drive:read', 'docs:read', 'docs:write', 'calendar:read', 'gmail:read'],
    usedBy: [{ slug: 'research-assistant', name: 'Research Assistant' }],
  },
  {
    name: 'pagerduty-oncall',
    adapter: 'apikey',
    actions: ['incident:read', 'incident:write', 'oncall:read'],
    usedBy: [],
  },
  {
    name: 'prod-cluster',
    adapter: 'kubernetes',
    actions: ['pods:read', 'logs:read', 'deployments:read', 'deployments:write'],
    usedBy: [{ slug: 'incident-responder', name: 'Incident Responder' }],
  },
  {
    name: 'legacy-webhook',
    adapter: 'apikey',
    actions: [],
    usedBy: [],
  },
];

/** Identifiers, adapters and agent names far longer than the columns and cards, and a connection many agents attach. */
export const LONG_CONNECTIONS: ConnectionRow[] = [
  {
    name: 'constellation-kubernetes-cluster-eu-west-production-primary',
    adapter: 'kubernetes',
    actions: [
      'pods:read',
      'pods:logs:read',
      'deployments:read',
      'deployments:write',
      'secrets:metadata:read',
      'namespaces:read',
      'nodes:read',
    ],
    usedBy: [
      { slug: 'incident-responder', name: 'Incident Responder' },
      {
        slug: 'platform-capacity-planning-and-cost-attribution-reviewer',
        name: 'Platform capacity planning and cost attribution reviewer',
      },
      ...Array.from({ length: 9 }, (_, i) => ({
        slug: `agent-${i}`,
        name: `Release Manager ${i + 1}`,
      })),
    ],
  },
  ...MOCK_CONNECTIONS,
];

/** A console connection that can be changed here. */
export const CONSOLE_ITEM: ConnectionItem = {
  name: 'acme-api',
  adapter: 'apikey',
  actions: ['read', 'write'],
  base_host: 'api.acme.example',
  config: { headers: [{ name: 'X-Api-Key' }], placeholder_env: 'ACME_API_KEY' },
  managed_by: 'console',
  state: 'connected',
  version: 3,
  credential_updated_at: '2026-12-20T09:30:00Z',
};

const row = (item: ConnectionItem, usedBy: ConnectionRow['usedBy'] = []): ConnectionRow => ({
  name: item.name,
  adapter: item.adapter,
  actions: item.actions,
  usedBy,
  item,
});

/** One of each owner: the console, a file, and one that is still connecting. */
export const MANAGED_CONNECTIONS: ConnectionRow[] = [
  row(CONSOLE_ITEM, [{ slug: 'issue-triager', name: 'Issue Triager' }]),
  row({
    name: 'prod-cluster',
    adapter: 'kubernetes',
    actions: ['pods:read', 'logs:read'],
    base_host: 'k8s.example.com:6443',
    managed_by: 'file',
    state: 'connected',
  }),
  row({
    name: 'staging-cluster',
    adapter: 'kubernetes',
    actions: ['pods:read'],
    base_host: 'k8s.staging.example.com',
    managed_by: 'console',
    state: 'connecting',
    version: 1,
  }),
];
