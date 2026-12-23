import type { McpServerItem } from '@keelgate/shared/console-items';
import type { McpCatalogTool, McpServer } from '@keelgate/shared/api';

/** Mock MCP servers and tool catalog for the page stories. */

const TENANT = 'ten_7c1e4a90';

const hoursAgo = (h: number): string => new Date(Date.now() - h * 3_600_000).toISOString();

const server = (
  partial: Partial<McpServer> & Pick<McpServer, 'name' | 'display_name' | 'description'>,
): McpServer => ({
  transport: 'streamable-http',
  caller_identity: 'none',
  endpoint: `https://mcp.internal/${partial.name}`,
  global: true,
  tool_count: 0,
  domains: [],
  last_synced: hoursAgo(1),
  status: 'healthy',
  ...partial,
});

const GITHUB_SLUG = 'github-example-org';

/**
 * The server a GitHub Integration projects. It is tenant-scoped, named after the integration,
 * and calls GitHub as the App installation.
 */
export const GITHUB = server({
  name: GITHUB_SLUG,
  display_name: 'GitHub example-org',
  description:
    'GitHub repositories, issues, pull requests and Actions in the example-org organization.',
  caller_identity: 'none',
  global: false,
  integration: GITHUB_SLUG,
  tool_count: 24,
  domains: ['repos', 'issues', 'pulls', 'actions', 'search'],
  last_synced: hoursAgo(0.2),
});

export const SLACK = server({
  name: 'slack',
  display_name: 'Slack',
  description: 'Post to channels, read threads and look up people in the connected workspace.',
  tool_count: 9,
  domains: ['chat', 'channels', 'users'],
  last_synced: hoursAgo(0.15),
});

export const LINEAR = server({
  name: 'linear',
  display_name: 'Linear',
  description: 'Create and triage issues, move work between cycles and read project status.',
  tool_count: 11,
  domains: ['issues', 'projects', 'cycles'],
  last_synced: hoursAgo(0.05),
});

export const POSTGRES = server({
  name: 'postgres-analytics',
  display_name: 'Postgres (analytics)',
  description: 'Read-only SQL against the analytics replica. Writes are rejected by the upstream.',
  global: false,
  tool_count: 3,
  domains: ['query', 'schema'],
  last_synced: hoursAgo(30),
  status: 'stale',
});

export const DOCS_SEARCH = server({
  name: 'docs-search',
  display_name: 'Docs search',
  description: 'Search the internal documentation and read a page.',
  global: false,
  tool_count: 6,
  domains: ['pages', 'search'],
  last_synced: hoursAgo(0.1),
});

export const KEELGATE = server({
  name: 'keelgate',
  display_name: 'keelgate Platform',
  // Only a global, first-party server is given the caller's token.
  caller_identity: 'forward',
  description:
    'Manage agents, runs, policy grants and models through the keelgate control plane. Every call is checked against your own grants.',
  endpoint: 'http://keelgate-mcp-gateway.keelgate-system.svc:8095/keelgate',
  tool_count: 18,
  domains: ['agents', 'runs', 'policy', 'models', 'triggers'],
  last_synced: hoursAgo(0.1),
});

export const CUSTOM = server({
  name: 'billing-internal',
  display_name: 'Billing (internal)',
  description: '',
  global: false,
  tool_count: 0,
  domains: [],
  last_synced: '',
  status: 'unknown',
});

export const MOCK_SERVERS: McpServer[] = [
  KEELGATE,
  GITHUB,
  SLACK,
  LINEAR,
  POSTGRES,
  DOCS_SEARCH,
  CUSTOM,
];

const tool = (slug: string, name: string, description: string): McpCatalogTool => ({
  tenant_id: TENANT,
  server_slug: slug,
  tool_name: name,
  scope: `mcp:${slug}:${name.replace('.', ':')}:use`,
  description,
});

export const GITHUB_TOOLS: McpCatalogTool[] = [
  tool(GITHUB_SLUG, 'repos.get', 'Get repository metadata, default branch and visibility.'),
  tool(GITHUB_SLUG, 'repos.list', 'List repositories the App installation can access.'),
  tool(GITHUB_SLUG, 'repos.get_file', 'Read a file or directory listing at a given ref.'),
  tool(GITHUB_SLUG, 'repos.create_branch', 'Create a branch from an existing ref.'),
  tool(GITHUB_SLUG, 'repos.push_files', 'Commit one or more file changes to a branch.'),
  tool(GITHUB_SLUG, 'issues.create', 'Open an issue with labels, assignees and a body.'),
  tool(GITHUB_SLUG, 'issues.get', 'Fetch an issue with its comments.'),
  tool(GITHUB_SLUG, 'issues.list', 'List issues filtered by state, label or assignee.'),
  tool(GITHUB_SLUG, 'issues.update', 'Edit the title, body, labels or state of an issue.'),
  tool(GITHUB_SLUG, 'issues.comment', 'Add a comment to an issue or pull request.'),
  tool(GITHUB_SLUG, 'pulls.create', 'Open a pull request from a head branch into a base branch.'),
  tool(GITHUB_SLUG, 'pulls.get', 'Fetch a pull request with its status and mergeability.'),
  tool(GITHUB_SLUG, 'pulls.list', 'List pull requests by state, base or author.'),
  tool(GITHUB_SLUG, 'pulls.get_diff', 'Return the unified diff for a pull request.'),
  tool(GITHUB_SLUG, 'pulls.review', 'Submit a review with inline comments.'),
  tool(GITHUB_SLUG, 'pulls.merge', 'Merge a pull request using merge, squash or rebase.'),
  tool(GITHUB_SLUG, 'actions.list_runs', 'List workflow runs for a repository or workflow.'),
  tool(GITHUB_SLUG, 'actions.get_run', 'Fetch a workflow run with job and step results.'),
  tool(GITHUB_SLUG, 'actions.get_logs', 'Download the logs for a failed job.'),
  tool(GITHUB_SLUG, 'actions.rerun', 'Re-run all or only the failed jobs of a workflow run.'),
  tool(
    GITHUB_SLUG,
    'search.code',
    'Search code across repositories the App installation can read.',
  ),
  tool(GITHUB_SLUG, 'search.issues', 'Search issues and pull requests with qualifiers.'),
  tool(GITHUB_SLUG, 'search.repos', 'Search repositories by name, topic or language.'),
  tool(GITHUB_SLUG, 'search.users', 'Look up users and organisations.'),
];

export const SLACK_TOOLS: McpCatalogTool[] = [
  tool('slack', 'chat.post_message', 'Post a message to a channel or thread.'),
  tool('slack', 'chat.update_message', 'Edit a message the app previously posted.'),
  tool('slack', 'chat.get_thread', 'Read every reply in a thread.'),
  tool('slack', 'channels.list', 'List public channels in the workspace.'),
  tool('slack', 'channels.history', 'Read recent messages from a channel.'),
  tool('slack', 'channels.join', 'Join a public channel.'),
  tool('slack', 'users.get', 'Look up a person by id or email.'),
  tool('slack', 'users.list', 'List people in the workspace.'),
  tool('slack', 'users.presence', 'Check whether a person is active.'),
];

export const KEELGATE_TOOLS: McpCatalogTool[] = [
  tool('keelgate', 'agents.list', 'List the agent types in this workspace.'),
  tool('keelgate', 'agents.get', 'Fetch one agent type with its grants and connectors.'),
  tool('keelgate', 'agents.create', 'Create an agent type from a name, model and system prompt.'),
  tool('keelgate', 'agents.update', 'Change an agent type configuration.'),
  tool('keelgate', 'runs.list', 'List recent runs, newest first.'),
  tool('keelgate', 'runs.start', 'Start a run of an agent type with an initial message.'),
  tool('keelgate', 'runs.get', 'Fetch a run with its state and summary.'),
  tool('keelgate', 'runs.events', 'Stream the event log for a run.'),
  tool('keelgate', 'runs.terminate', 'Stop an active run.'),
  tool('keelgate', 'policy.grants_list', 'List grants for a principal.'),
  tool('keelgate', 'policy.grants_create', 'Grant scopes to a principal, capped by your own.'),
  tool('keelgate', 'policy.scopes', 'List the scopes you are allowed to delegate.'),
  tool('keelgate', 'models.list', 'List models available to this workspace.'),
  tool('keelgate', 'models.providers_list', 'List configured model providers.'),
  tool('keelgate', 'triggers.list', 'List triggers and their sources.'),
  tool('keelgate', 'triggers.create', 'Create a webhook or cron trigger for an agent type.'),
  tool('keelgate', 'triggers.deliveries', 'List recent trigger deliveries.'),
  tool('keelgate', 'triggers.delete', 'Delete a trigger.'),
];

export const MOCK_TOOLS: McpCatalogTool[] = [...GITHUB_TOOLS, ...SLACK_TOOLS, ...KEELGATE_TOOLS];

/** Names, descriptions and capability lists far longer than a card or a table column. */
export const LONG_NAMED_SERVERS: McpServer[] = [
  server({
    name: 'internal-engineering-productivity-metrics-warehouse-eu-west',
    display_name: 'Engineering productivity metrics warehouse (EU West, production replica)',
    description:
      'Read-only access to the engineering productivity warehouse: deployment frequency, lead time, change failure rate and the per-team dashboards behind them, refreshed hourly from the replica in the EU West region.',
    global: false,
    tool_count: 63,
    domains: [
      'deployments',
      'lead-time',
      'change-failure-rate',
      'incident-timelines',
      'team-dashboards',
      'on-call-rotations',
    ],
    status: 'stale',
    last_synced: hoursAgo(75),
  }),
  server({
    name: 'x',
    display_name: 'X',
    description: '',
    tool_count: 0,
    domains: [],
    status: 'unknown',
    last_synced: '',
  }),
];

/** A console server that can be changed here. */
export const CONSOLE_SERVER_ITEM: McpServerItem = {
  name: 'tracker',
  display_name: 'Issue tracker',
  endpoint: 'https://mcp.tracker.example/mcp',
  global: false,
  auth_headers: [{ name: 'Authorization', prefix: 'Bearer ' }],
  headers: [{ name: 'x-workspace', value: 'platform' }],
  reintrospect_interval_seconds: 900,
  managed_by: 'console',
  state: 'connected',
  version: 2,
  credential_updated_at: '2026-12-20T09:30:00Z',
};

export const CONSOLE_SERVER: McpServer & { item: McpServerItem } = {
  name: 'tracker',
  display_name: 'Issue tracker',
  description: 'Issues and projects of the team.',
  transport: 'streamable_http',
  caller_identity: 'none',
  endpoint: 'https://mcp.tracker.example/mcp',
  global: false,
  tool_count: 2,
  domains: ['issues'],
  last_synced: '2026-12-23T08:00:00Z',
  status: 'healthy',
  item: CONSOLE_SERVER_ITEM,
};
