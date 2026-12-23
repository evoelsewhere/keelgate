import type { MockRequest } from '@keelgate/storybook/mock-api';
import type {
  ConnectionCatalogEntry,
  Connector,
  EffectiveAccess,
  EffectiveAccessPreviewRequest,
  SandboxImage,
  SetupResult,
} from '@keelgate/shared/api';
import { COMMON_PACKAGE_REGISTRIES } from '../_types';
import type { EnvironmentRow } from '../_types';

const MINUTE = 60_000;
const DAY = 24 * 60 * MINUTE;

/** An ISO timestamp the given number of milliseconds before now. */
const ago = (ms: number): string => new Date(Date.now() - ms).toISOString();

export const MOCK_CATALOG: ConnectionCatalogEntry[] = [
  {
    name: 'github-evoelsewhere',
    adapter: 'github_app',
    actions: [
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
    ],
    baseline: ['metadata:read'],
    qualifier: { name: 'repository', description: 'Repositories the installation can reach' },
  },
  {
    name: 'slack-engineering',
    adapter: 'slack_bot',
    actions: ['chat:post', 'chat:read', 'channels:read'],
    baseline: [],
    qualifier: null,
  },
  {
    name: 'linear-product',
    adapter: 'apikey',
    actions: ['issue:read', 'issue:write', 'comment:write'],
    baseline: [],
    qualifier: null,
  },
  {
    name: 'billing-api',
    adapter: 'apikey',
    actions: ['read', 'write'],
    baseline: [],
    qualifier: null,
  },
];

export const MOCK_ENVIRONMENTS: EnvironmentRow[] = [
  {
    id: '7c1f0a52-3b9e-4d1c-8a47-2f5e61b0c9d3',
    slug: 'dev-registries',
    name: 'Dev registries',
    sandboxImage: 'keelgate-base',
    size: { cpu: '2', memory: '4Gi', disk: '10Gi' },
    description: 'Public package registries needed to install dependencies.',
    egressHosts: [...COMMON_PACKAGE_REGISTRIES],
    connectors: [],
    createdAt: ago(41 * DAY),
    updatedAt: ago(3 * DAY),
    declared: false,
  },
  {
    id: 'a94d2e18-6c07-4f3b-b5d2-81e7c4f09a66',
    slug: 'code-review',
    name: 'Code review',
    sandboxImage: 'acme-go',
    size: { cpu: '4', memory: '8Gi', disk: '20Gi' },
    description: 'GitHub and Slack for reviewing pull requests and reporting back.',
    egressHosts: ['telemetry.keelgate.example'],
    software: [
      { name: 'postgresql', version: '18' },
      { name: 'redis', version: '8' },
      { name: 'chromium', version: '1.66' },
    ],
    variables: [{ name: 'GOFLAGS', value: '-mod=readonly' }],
    setupScript: 'git clone https://github.com/acme/payments\ncd payments && go mod download\n',
    usage: {
      runs: 14,
      days: 30,
      peak_memory_bytes: 2.4 * 2 ** 30,
      cpu_seconds: 212,
      out_of_memory_runs: 0,
      services: [
        {
          name: 'postgresql',
          peak_memory_bytes: 512 * 2 ** 20,
          memory_limit_bytes: 512 * 2 ** 20,
          out_of_memory_runs: 2,
        },
      ],
      suggestion: {
        size: 'medium',
        memory: '4Gi',
        reason:
          'The 14 runs in 30 days used at most 2.4 GB of 8 GB. Medium leaves room above that.',
      },
    },
    fit: { ok: true, reason: '' },
    agentGuide:
      "# Software in this sandbox\n\nDocker and `docker compose` do not exist here. The listed services take the place of a project's Compose file.\n\n## PostgreSQL 18 on localhost:5432\nDATABASE_URL=postgresql://dev:<password>@localhost:5432/dev\nConnect with $DATABASE_URL, or run psql.\n",
    connectors: [
      {
        connection: 'github-evoelsewhere',
        actions: ['contents:read', 'pulls:read', 'pulls:write'],
        resources: ['evoelsewhere/keelgate', 'evoelsewhere/keelgate-docs'],
      },
      { connection: 'slack-engineering', actions: ['chat:post'] },
    ],
    createdAt: ago(28 * DAY),
    updatedAt: ago(2 * 60 * MINUTE),
    declared: false,
  },
  {
    id: 'e03b7a91-52d4-4c8e-9f16-b7a2d85c3e40',
    slug: 'incident-response',
    name: 'Incident response',
    sandboxImage: 'acme-ops',
    size: { cpu: '1', memory: '2Gi', disk: '5Gi' },
    description: 'Read-only billing data plus paging and chat.',
    egressHosts: ['api.pagerduty.com', 'status.keelgate.example'],
    software: [{ name: 'postgresql', version: '16' }],
    outdatedSoftware: [{ name: 'postgresql', version: '16', runs_version: '18' }],
    fit: {
      ok: false,
      reason: 'Needs 14 GB of memory with its software, and the largest size is 13 GB.',
    },
    connectors: [
      {
        connection: 'billing-api',
        actions: ['read'],
      },
      { connection: 'slack-engineering', actions: ['chat:post', 'chat:read'] },
    ],
    createdAt: ago(19 * DAY),
    updatedAt: ago(5 * DAY),
    declared: false,
  },
  {
    id: '3f68c0d4-91ab-47e2-8d35-0c5b9e72a1f8',
    slug: 'locked-down',
    name: 'Locked down',
    sandboxImage: 'keelgate-base',
    size: { cpu: '2', memory: '4Gi', disk: '10Gi' },
    description: '',
    egressHosts: [],
    connectors: [],
    createdAt: ago(60 * DAY),
    updatedAt: ago(60 * DAY),
    declared: false,
  },
  {
    id: 'b52e9f03-7a18-4b6d-a0c4-d1387e45f2b9',
    slug: 'product-triage',
    name: 'Product triage',
    sandboxImage: 'acme-node',
    size: { cpu: '2', memory: '4Gi', disk: '10Gi' },
    description: 'Linear issues with a single outbound host for release notes.',
    egressHosts: ['releases.keelgate.example'],
    connectors: [{ connection: 'linear-product', actions: ['issue:read', 'issue:write'] }],
    createdAt: ago(9 * DAY),
    updatedAt: ago(9 * DAY),
    declared: false,
  },
];

export const MOCK_IMAGES: SandboxImage[] = [
  {
    name: 'acme-go',
    description: 'Go 1.26, buf and golangci-lint on the keelgate base image.',
    image: 'registry.acme.example/sandbox/go:1.26',
    digest: 'sha256:5c1e',
    valid: true,
    warm: true,
  },
  {
    name: 'acme-node',
    description: 'Node 22 and pnpm on the keelgate base image.',
    image: 'registry.acme.example/sandbox/node:22',
    digest: 'sha256:9f02',
    valid: true,
    warm: false,
  },
  {
    name: 'acme-ops',
    description: 'Terraform and the AWS CLI for incident work.',
    image: 'registry.acme.example/sandbox/ops:3',
    valid: false,
    problem: 'image runs as uid 0, want uid 100',
    warm: false,
  },
  {
    name: 'keelgate-base',
    description: 'The keelgate base image.',
    image: 'ghcr.io/evoelsewhere/keelgate-sandbox-base:1.0.0',
    digest: 'sha256:ab12',
    valid: true,
    warm: true,
  },
];

export const MANY_ENVIRONMENTS: EnvironmentRow[] = [
  ...MOCK_ENVIRONMENTS,
  ...Array.from({ length: 18 }, (_, i): EnvironmentRow => {
    const n = String(i + 1).padStart(2, '0');
    return {
      id: `c${n}0a1b2-0000-4000-8000-00000000${n}00`,
      slug: `team-sandbox-${n}`,
      name: `Team sandbox ${n}`,
      sandboxImage: i % 2 === 0 ? 'acme-go' : 'keelgate-base',
      size: { cpu: '2', memory: '4Gi', disk: '10Gi' },
      description: i % 2 === 0 ? `Scratch environment for team ${n}.` : '',
      egressHosts: i % 3 === 0 ? [] : COMMON_PACKAGE_REGISTRIES.slice(0, 1 + (i % 5)),
      connectors:
        i % 4 === 0 ? [{ connection: 'github-evoelsewhere', actions: ['contents:read'] }] : [],
      createdAt: ago((i + 2) * DAY),
      updatedAt: ago((i + 1) * DAY),
      declared: false,
    };
  }),
];

/** Hosts the egress gateway adds for an adapter once a connection is attached. */
const ADAPTER_HOSTS: Record<string, string[]> = {
  github_app: [
    'github.com',
    'api.github.com',
    'uploads.github.com',
    'codeload.github.com',
    '*.githubusercontent.com',
  ],
  slack_bot: ['slack.com', 'api.slack.com'],
  apikey: ['api.linear.app'],
};

/** Answers the live preview the environment wizard calls, resolving the draft the way the backend does. */
export function previewHandler(request: MockRequest): { data: EffectiveAccess } {
  const draft = request.body as EffectiveAccessPreviewRequest;
  const own = draft.connectivity.mode === 'whitelist' ? (draft.connectivity.hosts ?? []) : [];
  const connectors: Connector[] = draft.connectors;
  const connectorEgress = connectors.map((c) => {
    const adapter = MOCK_CATALOG.find((e) => e.name === c.connection)?.adapter ?? '';
    return { connection: c.connection, adapter, hosts: ADAPTER_HOSTS[adapter] ?? [] };
  });
  const hosts = [...new Set([...own, ...connectorEgress.flatMap((e) => e.hosts)])].sort();
  return {
    data: {
      open: false,
      own_hosts: own,
      environments: [],
      environment_hosts: [],
      connector_egress: connectorEgress,
      connectors,
      hosts,
    },
  };
}

/** One result of each kind, the last from an agent that acts for people. */
export const MOCK_SETUP_RESULTS: SetupResult[] = [
  {
    agent_type_id: 'agent-review',
    run_id: 'run-1',
    status: 'ready',
    ran_at: '2026-12-23T09:12:00Z',
    used_at: '2026-12-23T11:00:00Z',
    expires_at: '2026-12-30T09:12:00Z',
    duration_seconds: 41,
    exit_code: 0,
    size_bytes: 320 * 2 ** 20,
  },
  {
    agent_type_id: 'agent-triage',
    run_id: 'run-2',
    status: 'failed',
    ran_at: '2026-12-22T17:40:00Z',
    used_at: '2026-12-22T17:40:00Z',
    duration_seconds: 125,
    exit_code: 2,
    size_bytes: 0,
    output:
      'go: downloading github.com/acme/ledger v1.4.0\ngo: github.com/acme/ledger@v1.4.0: reading go.mod: 403 Forbidden',
  },
  {
    agent_type_id: 'agent-assistant',
    run_id: 'run-3',
    status: 'failed',
    ran_at: '2026-12-21T08:05:00Z',
    used_at: '2026-12-21T08:05:00Z',
    duration_seconds: 600,
    exit_code: -1,
    size_bytes: 0,
  },
];

export const MOCK_SETUP_AGENTS = [
  { id: 'agent-review', slug: 'code-review', name: 'Code reviewer' },
  { id: 'agent-triage', slug: 'triage', name: 'Issue triage' },
  { id: 'agent-assistant', slug: 'assistant', name: 'Assistant', identity_mode: 'delegated' },
];
