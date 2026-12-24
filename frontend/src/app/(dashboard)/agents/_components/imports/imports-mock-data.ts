import type { RepositoryImport, RepositoryImportPreview } from '@keelgate/shared/api';

/** What the mock repository would bring: a new environment, a new agent and trigger, and one agent that exists. */
export const IMPORT_PREVIEW: RepositoryImportPreview = {
  name: 'Factory',
  repository: 'acme/agents',
  commit: '4f1c9a27d0b3e5866a1f0c2d9e7b8a6543210fed',
  items: [
    {
      kind: 'environments',
      name: 'factory-dev',
      label: 'Factory dev',
      detail: 'keelgate-base · 2 CPU, 4Gi · 14 hosts',
      action: 'create',
    },
    {
      kind: 'agents',
      name: 'factory-builder',
      label: 'Builder',
      detail: 'claude-sonnet-5-6 · writes contents, pull_requests of github-acme',
      action: 'create',
    },
    {
      kind: 'agents',
      name: 'factory-po',
      label: 'Product owner',
      detail: 'claude-sonnet-5-6 · writes issues of github-acme',
      action: 'take_over',
    },
    {
      kind: 'triggers',
      name: 'factory-spec',
      label: 'factory-spec',
      detail: 'issues.labeled · starts factory-po',
      action: 'create',
    },
  ],
};

/** A whole factory, which the console has already. */
export const FULL_PREVIEW: RepositoryImportPreview = {
  ...IMPORT_PREVIEW,
  items: [
    ...['dev', 'desk'].map((name) => ({
      kind: 'environments' as const,
      name: `factory-${name}`,
      label: `Factory ${name}`,
      detail: 'keelgate-base · 1 CPU, 512Mi',
      action: 'take_over' as const,
    })),
    ...['Scoper', 'Builder', 'Product owner', 'QA', 'Watcher', 'Coordinator', 'Risk reviewer'].map(
      (label) => ({
        kind: 'agents' as const,
        name: label.toLowerCase().replace(' ', '-'),
        label,
        detail: 'claude-sonnet-5-6 · writes issues of github-acme',
        action: 'take_over' as const,
      }),
    ),
    ...['spec', 'spec-check', 'build', 'build-check', 'qa', 'review', 'comment'].map((name) => ({
      kind: 'triggers' as const,
      name: `factory-${name}`,
      label: `factory-${name}`,
      detail: 'issues · starts scoper',
      action: name === 'comment' ? ('create' as const) : ('take_over' as const),
    })),
  ],
};

const applied = (
  kind: RepositoryImport['items'][number]['kind'],
  name: string,
): RepositoryImport['items'][number] => ({
  kind,
  name,
  id: name,
  outcome: 'Projected',
  ready: true,
});

export const SYNCED_IMPORT: RepositoryImport = {
  id: 'imp-1',
  name: 'Factory',
  connection: 'github-acme',
  repository: 'acme/agents',
  branch: '',
  follow: true,
  start_disabled: true,
  approved_by: { id: 'u-1', name: 'An Example' },
  approved_at: '2026-12-24T08:00:00Z',
  commit: IMPORT_PREVIEW.commit,
  settled: true,
  items: [
    applied('environments', 'factory-dev'),
    applied('agents', 'factory-builder'),
    applied('agents', 'factory-po'),
    applied('triggers', 'factory-spec'),
  ],
  checked_at: '2026-12-24T09:00:00Z',
  applied_at: '2026-12-24T08:30:00Z',
  created_at: '2026-12-24T08:00:00Z',
};

/** One agent asks for more than the person who approved the import may give. */
export const REFUSED_IMPORT: RepositoryImport = {
  ...SYNCED_IMPORT,
  id: 'imp-2',
  name: 'Support',
  repository: 'acme/support-agents',
  branch: 'live',
  items: [
    applied('agents', 'triage'),
    {
      kind: 'agents',
      name: 'release-notes',
      outcome: 'Invalid',
      message: 'needs rights that An Example does not have: github:contents:write',
      ready: false,
    },
  ],
};

/** A later commit brought an agent whose name one of the console has. */
export const TAKEN_IMPORT: RepositoryImport = {
  ...SYNCED_IMPORT,
  id: 'imp-4',
  items: [
    ...SYNCED_IMPORT.items,
    {
      kind: 'agents',
      name: 'factory-qa',
      outcome: 'NameConflict',
      message: 'an agent built in the console has this name',
      ready: false,
      replaceable: true,
    },
  ],
};

export const UNREADABLE_IMPORT: RepositoryImport = {
  ...SYNCED_IMPORT,
  id: 'imp-3',
  name: 'Docs',
  repository: 'acme/docs-agents',
  follow: false,
  error: 'keelgate.yml: version 2 is not supported. Use version 1.',
};
