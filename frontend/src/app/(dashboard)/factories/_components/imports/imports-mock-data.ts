import type { RepositoryImportPreview } from '@keelgate/shared/api';

/** What the mock repository would bring: a new environment, a new agent and trigger, and one agent that exists. */
export const IMPORT_PREVIEW: RepositoryImportPreview = {
  name: 'Factory',
  repository: 'example-org/agents',
  commit: '4f1c9a27d0b3e5866a1f0c2d9e7b8a6543210fed',
  items: [
    {
      kind: 'environments',
      name: 'factory-dev',
      label: 'Factory dev',
      detail: 'keelgate-base, 2 CPU and 4Gi, 14 hosts',
      action: 'create',
    },
    {
      kind: 'agents',
      name: 'factory-builder',
      label: 'Builder',
      detail: 'claude-sonnet-5-6 · writes contents, pull_requests of github-example-org',
      action: 'create',
    },
    {
      kind: 'agents',
      name: 'factory-po',
      label: 'Product owner',
      detail: 'claude-sonnet-5-6 · writes issues of github-example-org',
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
      detail: 'keelgate-base, 1 CPU and 512Mi',
      action: 'take_over' as const,
    })),
    ...['Scoper', 'Builder', 'Product owner', 'QA', 'Watcher', 'Coordinator', 'Risk reviewer'].map(
      (label) => ({
        kind: 'agents' as const,
        name: label.toLowerCase().replace(' ', '-'),
        label,
        detail: 'claude-sonnet-5-6 · writes issues of github-example-org',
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
