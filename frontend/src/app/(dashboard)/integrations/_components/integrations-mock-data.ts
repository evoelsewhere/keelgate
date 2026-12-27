import type { MockRequest, MockRoutes } from '@keelgate/storybook/mock-api';
import type {
  FormProvider,
  Integration,
  IntegrationFault,
  IntegrationLinkCounts,
  IntegrationMember,
  IntegrationMembersResponse,
  IntegrationProvider,
  IntegrationSetup,
  ProviderSetup,
  WebhookSource,
} from '@keelgate/shared/api';
import { MEMBERS_PAGE_SIZE } from '../_types';
import type { IntegrationsList } from '../_types';

const HOUR = 60 * 60_000;
const DAY = 24 * HOUR;

/** The tenant's members. */
const PEOPLE = [
  'Dev Operator',
  'Dana Lee',
  'Sam Carter',
  'Alex Morgan',
  'Jamie Fox',
  'Chris Young',
  'Pat Kelly',
  'Robin Hill',
  'Kim Wells',
  'Jo Baker',
  'Max Reed',
  'Ali Shaw',
];

/** How many triggers and agents use an integration of each provider in the mock tenant. */
const USED_BY: Record<IntegrationProvider, { triggers: number; agents: number }> = {
  github: { triggers: 5, agents: 5 },
  slack: { triggers: 2, agents: 2 },
  plane: { triggers: 3, agents: 2 },
  gitlab: { triggers: 4, agents: 3 },
  atlassian: { triggers: 3, agents: 3 },
  servicenow: { triggers: 0, agents: 2 },
};

function faultOf(kind: IntegrationFault['kind'], name: string): IntegrationFault {
  switch (kind) {
    case 'needs_setup':
      return {
        kind,
        reason: 'Trigger source has no signing secret',
        message: `Trigger source ${name} is waiting for a signing secret: Secret ${name} has no key signingSecret.`,
      };
    case 'invalid_manifest':
      return {
        kind,
        reason: 'spec.github.installationId must be greater than 0',
        message:
          'The declared resource was refused: spec.github.installationId must be greater than 0. The last accepted version still runs.',
      };
    case 'out_of_sync':
      return {
        kind,
        reason: 'Connection not updated',
        message: `Connection ${name} was not updated: a Connection with that name exists and does not belong to this integration.`,
      };
    case 'expiring':
      return {
        kind,
        reason: 'The comment token expires in 5 days',
        message:
          'It ends on 30 December 2026 at 13:00 UTC. Comments are not posted after that. Replace it before.',
      };
    case 'failing':
      return {
        kind,
        reason: 'MCP server is unreachable',
        message: `MCP server ${name} is unreachable: its tools were last listed 2 hours ago.`,
      };
  }
}

export interface IntegrationParams {
  name: string;
  provider: IntegrationProvider;
  /** The outside account in the provider's noun. */
  account?: string;
  fault?: IntegrationFault['kind'];
  /** How many of the tenant's members have an account linked. */
  linked?: number;
  /** How many of the linked were matched by email. */
  byEmail?: number;
  /** False leaves the integration with no trigger using it. */
  triggers?: boolean;
}

/** An integration as the API returns it, with the tenant's members and their link to it. */
export interface MockIntegration {
  integration: Integration;
  people: { members: IntegrationMember[]; linked: number };
}

/** One integration and its people, from the few things the stories vary. */
export function buildIntegration({
  name,
  provider,
  account = provider === 'github' ? 'example-org' : 'Engineering',
  fault,
  linked = provider === 'github' ? 8 : 10,
  byEmail = 0,
  triggers = true,
}: IntegrationParams): MockIntegration {
  const members = PEOPLE.map((person, i): IntegrationMember => {
    const handle = person.toLowerCase().replace(' ', '.');
    const member = { id: `usr_${handle}`, email: `${handle}@example.org`, display_name: person };
    if (i >= linked) return { ...member, method: null };
    return {
      ...member,
      // GitHub shows a login. Slack shows the display name, never the user id.
      external_display_name: provider === 'github' ? handle.replace('.', '-') : person,
      method: i >= linked - byEmail ? 'email' : 'link',
      linked_at: new Date(Date.now() - (i * 5 + 2) * DAY - i * 3 * HOUR).toISOString(),
    };
  });
  return {
    integration: {
      name,
      provider,
      display_name: account,
      repository: 'github.com/example-org/platform-config',
      trigger_source: name,
      connection: provider === 'github' ? name : '',
      mcp_server: provider === 'github' ? name : '',
      webhook_path: '/api/v1/webhooks/0b6c1a52-7f0e-4c0b-9a55-0c0a4f1f2a11',
      account_linking: { enabled: true, email_matching: byEmail > 0 },
      triggers: triggers ? USED_BY[provider].triggers : 0,
      agents: USED_BY[provider].agents,
      source: 'declared',
      state: 'connected',
      ...(fault !== undefined && { fault: faultOf(fault, name) }),
    },
    people: { members, linked: Math.min(linked, PEOPLE.length) },
  };
}

export const GITHUB = buildIntegration({ name: 'github-example-org', provider: 'github' });

export const SLACK = buildIntegration({ name: 'slack-engineering', provider: 'slack', byEmail: 3 });

export const SLACK_NEEDS_SETUP = buildIntegration({
  name: 'slack-support',
  provider: 'slack',
  account: 'Support',
  fault: 'needs_setup',
  triggers: false,
  linked: 0,
});

export const DEFAULT_INTEGRATIONS: MockIntegration[] = [GITHUB, SLACK, SLACK_NEEDS_SETUP];

function many(
  name: string,
  account: string,
  linked: number,
  fault?: IntegrationFault['kind'],
): MockIntegration {
  const provider = name.startsWith('github') ? 'github' : 'slack';
  return buildIntegration({ name, provider, account, linked, fault });
}

/** Twelve integrations with long names and every fault. */
export const MANY_INTEGRATIONS: MockIntegration[] = [
  GITHUB,
  many('github-example-org-open-source-and-community-repositories', 'example-org-oss', 6),
  many('github-sandbox', 'example-org-sandbox', 9),
  SLACK,
  SLACK_NEEDS_SETUP,
  many('slack-customer-success-shared-channels-emea-and-apac', 'Customer Success', 11),
  many('github-data-platform', 'example-org-data', 5, 'failing'),
  many('slack-incidents', 'Incidents', 8),
  many('github-mobile', 'example-org-mobile', 3, 'invalid_manifest'),
  many('slack-leadership', 'Leadership', 0),
  many('github-infrastructure-live', 'example-org-infra', 10, 'out_of_sync'),
  many('slack-partners', 'Partners', 4),
];

/** The list the BFF returns for these integrations. `people: false` is a reader who cannot see the tenant's people. */
export function listOf(
  rows: MockIntegration[],
  people = true,
  apiAuthoring = true,
): IntegrationsList {
  const linkCounts: IntegrationLinkCounts = {
    members: PEOPLE.length,
    linked: Object.fromEntries(rows.map((row) => [row.integration.name, row.people.linked])),
  };
  return {
    integrations: rows.map((row) => row.integration),
    linkCounts: people ? linkCounts : null,
    apiAuthoring,
  };
}

/** A BFF failure with the status a story needs. */
export function failure(status: number): Response {
  return new Response(JSON.stringify({ code: 'error', message: 'error' }), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

/** One page of members as identity answers it: searched, filtered, in name order. */
export function membersPage(
  { people }: MockIntegration,
  query: URLSearchParams,
): IntegrationMembersResponse {
  const search = (query.get('search') ?? '').toLowerCase();
  const state = query.get('state');
  const page = Number(query.get('page') ?? '1');
  const matches = people.members
    .filter((m) => `${m.display_name} ${m.email}`.toLowerCase().includes(search))
    .filter((m) => !state || (state === 'linked') === (m.method !== null))
    .sort((a, b) => a.display_name.localeCompare(b.display_name));
  return {
    members: matches.slice((page - 1) * MEMBERS_PAGE_SIZE, page * MEMBERS_PAGE_SIZE),
    total: matches.length,
    linked: people.linked,
    page,
    limit: MEMBERS_PAGE_SIZE,
  };
}

/** The webhook source of an integration, which by default has just received an event. */
export function sourceOf(
  { integration }: MockIntegration,
  overrides: Partial<WebhookSource> = {},
): WebhookSource {
  return {
    id: integration.webhook_path.split('/').pop() ?? '',
    tenant_id: 'example',
    name: integration.name,
    provider: integration.provider,
    enabled: true,
    created_at: new Date(Date.now() - DAY).toISOString(),
    updated_at: new Date(Date.now() - DAY).toISOString(),
    accepted_count: 12,
    last_accepted_at: new Date(Date.now() - HOUR).toISOString(),
    rejection_count: 0,
    ...overrides,
  };
}

/** A source that has seen nothing yet. */
export const NO_EVENTS: Partial<WebhookSource> = { accepted_count: 0, last_accepted_at: undefined };

/** The BFF routes of one integration's page. */
export function detailRoutes(mock: MockIntegration): MockRoutes {
  return {
    'GET /api/integrations/:name': { data: mock.integration },
    'GET /api/integrations/:name/members': ({ url }: MockRequest) => ({
      data: membersPage(mock, url.searchParams),
    }),
    'GET /api/trigger-sources': { data: [sourceOf(mock)] },
  };
}

/** An integration that was created in the console. */
export function fromConsole(
  mock: MockIntegration,
  overrides: Partial<Integration> = {},
): MockIntegration {
  const { name } = mock.integration;
  return {
    ...mock,
    integration: {
      ...mock.integration,
      repository: '',
      source: 'console',
      console: {
        version: 3,
        created_by: 'usr_dev.operator',
        created_at: '2026-12-20T10:00:00Z',
        updated_at: '2026-12-21T10:00:00Z',
        credential_updated_at: '2026-12-22T10:00:00Z',
        account_linking: true,
        tools: true,
        feedback: true,
        settings_url: `https://github.com/organizations/example-org/settings/apps/keelgate-${name}`,
        installation_url: 'https://github.com/organizations/example-org/settings/installations/123',
      },
      ...overrides,
    },
  };
}

export const CONSOLE_GITHUB = fromConsole(GITHUB);

const SETTINGS: Partial<Record<IntegrationProvider, { url: string; account: string }>> = {
  slack: { url: 'https://api.slack.com/apps', account: 'T04EXAMPLE' },
  gitlab: {
    url: 'https://gitlab.example.org/example-org/platform',
    account: 'example-org/platform',
  },
  plane: { url: 'https://app.plane.so/example/settings', account: 'example' },
  atlassian: { url: 'https://admin.atlassian.com', account: 'example-org.atlassian.net' },
  servicenow: { url: 'https://example.service-now.com', account: 'example.service-now.com' },
};

/** A console integration of a provider with a form. */
export function fromForm(
  provider: FormProvider,
  settings: Partial<NonNullable<Integration['console']>> = {},
  overrides: Partial<Integration> = {},
): MockIntegration {
  const mock = fromConsole(
    buildIntegration({ name: `${provider}-example`, provider, linked: 4 }),
    overrides,
  );
  const { url, account } = SETTINGS[provider] ?? { url: '', account: '' };
  return {
    ...mock,
    integration: {
      ...mock.integration,
      // ServiceNow has tools alone.
      ...(provider === 'servicenow' && {
        trigger_source: '',
        connection: '',
        mcp_server: mock.integration.name,
        webhook_path: '',
        account_linking: { enabled: false, email_matching: false },
      }),
      console: {
        ...mock.integration.console!,
        ...(provider === 'servicenow' && { account_linking: false }),
        settings_url: url,
        installation_url: '',
        account,
        ...(provider === 'gitlab' && { address: 'https://gitlab.example.org' }),
        client_id: 'example-client-id',
        ...settings,
      },
    },
  };
}

export const CONSOLE_SLACK = fromForm('slack');

/** A token without the scopes of two features, and no sign-in client. */
export const WARNED_GITLAB = fromForm(
  'gitlab',
  {
    account_linking: false,
    client_id: undefined,
    warnings: [{ code: 'missing_scope', field: 'token', scopes: ['write_repository', 'mcp'] }],
  },
  { account_linking: { enabled: false, email_matching: false } },
);

/** A started setup of a form, with the values to copy. */
export function formSetup(provider: ProviderSetup['provider']): ProviderSetup {
  const webhook = 'https://api.example.org/api/v1/webhooks/0b6c1a52-7f0e-4c0b-9a55-0c0a4f1f2a11';
  return {
    id: '0b6c1a52-7f0e-4c0b-9a55-0c0a4f1f2a11',
    provider,
    name: `${provider}-example`,
    organization: '',
    stage: 'created',
    install_url: '',
    expires_at: new Date(Date.now() + 7 * DAY).toISOString(),
    created_at: new Date().toISOString(),
    webhook_url: webhook,
    callback_url: 'https://console.example.org/api/integration-links/callback',
    ...(provider === 'slack' && {
      manifest: '{}',
      create_url: 'https://api.slack.com/apps?manifest_json=%7B%7D&new_app=1',
    }),
  };
}

/** Saved, and not yet part of the running configuration. */
export const CONNECTING_GITHUB = fromConsole(
  buildIntegration({ name: 'github', provider: 'github', linked: 0, triggers: false }),
  { state: 'connecting' },
);

/** A console integration whose saved key cannot be read. */
export const UNREADABLE_GITHUB = fromConsole(GITHUB, {
  fault: {
    kind: 'failing',
    reason: 'Credential cannot be read',
    message: 'The credential cannot be read. Enter it again.',
  },
});

const minutesAgo = (n: number) => new Date(Date.now() - n * 60_000).toISOString();

/** A check two minutes ago, which found nothing. */
export const CHECKED_GITHUB = fromConsole(GITHUB, {
  check: { checked_at: minutesAgo(2), answered: true },
});

/** Three checks in a row found that GitHub refuses the App's key. */
export const REFUSED_KEY_GITHUB = fromConsole(GITHUB, {
  check: { checked_at: minutesAgo(2), answered: true },
  fault: {
    kind: 'failing',
    reason: "GitHub refuses the App's key",
    message:
      'The private key was deleted on GitHub, or it is not one of this App. Create a new key there and replace this one.',
  },
});

/** The comment token ends soon, and works still. */
export const EXPIRING_TOKEN_GITHUB = fromConsole(GITHUB, {
  console: { ...CONSOLE_GITHUB.integration.console!, comment_account: 'example-bot' },
  check: { checked_at: minutesAgo(1), answered: true },
  fault: faultOf('expiring', 'github'),
});

/** GitHub did not answer the last check. */
export const UNANSWERED_GITHUB = fromConsole(GITHUB, {
  check: { checked_at: minutesAgo(125), answered: false },
});

const IN_A_WEEK = new Date(Date.now() + 7 * DAY).toISOString();

/** One setup at each stage. */
export const SETUPS: IntegrationSetup[] = [
  {
    id: 'a7a5f3c2-0b1f-4c61-9d8e-2f6f1c9b4d10',
    provider: 'github',
    name: 'github-sandbox',
    organization: 'example-org',
    stage: 'app_created',
    install_url: 'https://github.com/apps/keelgate-example-org/installations/new',
    expires_at: IN_A_WEEK,
    created_at: new Date().toISOString(),
  },
  {
    id: 'b2c4d6e8-1a2b-4c3d-8e9f-0a1b2c3d4e5f',
    provider: 'github',
    name: 'github-personal',
    organization: '',
    stage: 'created',
    install_url: '',
    expires_at: IN_A_WEEK,
    created_at: new Date().toISOString(),
  },
];
