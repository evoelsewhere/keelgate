import type { EnvironmentSuggestion, TeamService } from '@keelgate/shared/api';

export const SERVICE_LIST: TeamService[] = [
  {
    name: 'billing-stub',
    software: 'custom/billing-stub',
    description: 'A stand-in for the billing API.',
    usage: 'Call $BILLING_URL. It keeps nothing between runs.',
    image: 'registry.acme.example/team/billing-stub:2.1',
    digest: `sha256:${'a'.repeat(64)}`,
    port: 8099,
    also_ports: [8100],
    user: '1000:1000',
    memory: '256Mi',
    start_seconds: 30,
    env: { LEDGER: 'memory', TOKEN: '{{password}}' },
    variables: { BILLING_URL: 'http://localhost:8099' },
    tmpfs: ['/tmp'],
    version: 3,
    registry_host: 'registry.acme.example',
    has_credentials: true,
    environments: ['Payments', 'Web app'],
  },
  {
    name: 'search-index',
    software: 'custom/search-index',
    description: 'The product search engine with the company plugins.',
    usage: 'Search at $SEARCH_URL. Create the index with make index first.',
    image: 'registry.acme.example/platform/search:9',
    digest: `sha256:${'b'.repeat(64)}`,
    port: 9200,
    user: '999:999',
    memory: '2Gi',
    start_seconds: 90,
    version: 1,
    registry_host: 'registry.acme.example',
    download_error: 'no space left on device',
  },
];

export const SUGGESTION: EnvironmentSuggestion = {
  sandbox_image: {
    name: 'keelgate-go',
    reason: 'go.mod asks for Go 1.26.',
    file: 'go.mod',
  },
  software: [
    {
      name: 'postgresql',
      label: 'PostgreSQL',
      version: '18',
      reason: 'Service db runs postgres.',
      file: 'compose.yaml',
    },
    {
      name: 'redis',
      label: 'Redis',
      version: '8',
      reason: 'Service cache runs valkey/valkey.',
      file: 'compose.yaml',
    },
    {
      name: 'node',
      label: 'Node.js',
      version: '22',
      reason: 'The project asks for Node.js 22.',
      file: '.nvmrc',
    },
  ],
  size: { name: 'medium', reason: 'Enough for most projects.' },
  template: { name: 'go-service', label: 'Go service', reason: 'It holds this image.' },
  missing: [
    {
      name: 'ghcr.io/acme/ledger:3',
      text: 'Service ledger has no match. Add it under Your services.',
      file: 'compose.yaml',
    },
  ],
  hints: [
    { text: 'It uses Testcontainers, which cannot run here: use the services.', file: 'go.mod' },
  ],
  files: ['compose.yaml', 'go.mod', '.nvmrc'],
};
