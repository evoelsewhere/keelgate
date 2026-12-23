/** Words and addresses of skill sources, previews and uploads. */

import type {
  CreateSkillDraftRequest,
  SkillPluginPart,
  SkillSourceKind,
} from '@keelgate/shared/api';

/** What a preview's address keeps, so that an expired one can start again. */
export function draftQuery(request: CreateSkillDraftRequest): string {
  const query = new URLSearchParams({ address: request.address });
  if (request.catalog) query.set('catalog', request.catalog);
  if (request.integration) query.set('integration', request.integration);
  return query.toString();
}

export const KIND_LABEL: Record<SkillSourceKind, string> = {
  marketplace: 'Marketplace',
  repository: 'Repository',
  upload: 'Uploads',
};

const PART_LABEL: Record<string, string> = {
  hooks: 'Hooks',
  commands: 'Commands',
  agents: 'Agents',
  mcpServers: 'MCP servers',
  mcp: 'MCP servers',
  lspServers: 'Language servers',
  lsp: 'Language servers',
  rules: 'Rules',
};

/** "Hooks (hooks/hooks.json)". */
export function partLine({ kind, names }: SkillPluginPart): string {
  const label = PART_LABEL[kind] ?? kind;
  return names?.length ? `${label} (${names.join(', ')})` : label;
}

export const shortCommit = (commit: string) => commit.slice(0, 7);

/**
 * The repository on GitHub, at a commit of its own when one is given. `webUrl` is the address
 * skills-service answers with, since GitHub Enterprise Server has its own.
 */
export function githubUrl(webUrl: string, repository: string, at?: string): string {
  const path = repository.split('/').map(encodeURIComponent).join('/');
  return `${webUrl}/${path}${at ? `/tree/${encodeURIComponent(at)}` : ''}`;
}
