import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { dashboardPage } from '@keelgate/storybook/dashboard-frame';
import type { MockRoutes } from '@keelgate/storybook/mock-api';
import { IntegrationDetailPage } from './integration-detail-page';
import {
  CHECKED_GITHUB,
  CONNECTING_GITHUB,
  CONSOLE_GITHUB,
  CONSOLE_SLACK,
  EXPIRING_TOKEN_GITHUB,
  GITHUB,
  NO_EVENTS,
  WARNED_GITLAB,
  fromForm,
  sourceOf,
  SLACK,
  SLACK_NEEDS_SETUP,
  REFUSED_KEY_GITHUB,
  UNANSWERED_GITHUB,
  UNREADABLE_GITHUB,
  buildIntegration,
  detailRoutes,
  failure,
} from './integrations-mock-data';
import { PHONE, TABLET } from '@keelgate/components/story-viewports';

/** A story at one integration's address, with the BFF answering from `routes`. */
function at(name: string, routes: MockRoutes): Story {
  return {
    parameters: {
      nextjs: { appDirectory: true, navigation: { pathname: `/integrations/${name}` } },
    },
    args: { name },
    decorators: [dashboardPage(routes)],
  };
}

/**
 * One integration: whether it works and what to do if not, what uses it, and
 * the people who have linked an account.
 */
const meta: Meta<typeof IntegrationDetailPage> = {
  title: 'Pages/Integrations/Detail',
  component: IntegrationDetailPage,
  parameters: { layout: 'fullscreen' },
};

export default meta;
type Story = StoryObj<typeof IntegrationDetailPage>;

const GITHUB_NAME = GITHUB.integration.name;

export const GitHub: Story = at(GITHUB_NAME, detailRoutes(GITHUB));

/** Created in the console, with its actions. `GitHub` above is declared in a file and has none. */
export const Console: Story = at(CONSOLE_GITHUB.integration.name, detailRoutes(CONSOLE_GITHUB));

/** Saved, and not yet running. */
export const Connecting: Story = at('github', detailRoutes(CONNECTING_GITHUB));

/** The saved key cannot be read: it has to be entered again. */
export const CredentialFault: Story = at(
  UNREADABLE_GITHUB.integration.name,
  detailRoutes(UNREADABLE_GITHUB),
);

/** Checked by using it, and nothing found. */
export const Checked: Story = at('github', detailRoutes(CHECKED_GITHUB));

/** GitHub refused the key three times in a row. */
export const KeyRefused: Story = at('github', detailRoutes(REFUSED_KEY_GITHUB));

/** The token of the comment account ends in some days. */
export const TokenExpires: Story = at('github', detailRoutes(EXPIRING_TOKEN_GITHUB));

/** GitHub was not reached at the last check, which is no fault of the integration. */
export const CheckUnanswered: Story = at('github', detailRoutes(UNANSWERED_GITHUB));

/** Opens one of the actions of a console integration. */
const press =
  (name: string): NonNullable<Story['play']> =>
  async ({ canvasElement }) => {
    const canvas = within(canvasElement.ownerDocument.body);
    await userEvent.click(await canvas.findByRole('button', { name }));
  };

export const Edit: Story = { ...Console, play: press('Edit') };

export const ReplacePrivateKey: Story = { ...Console, play: press('Replace private key') };

export const Disconnect: Story = {
  ...at(CONSOLE_GITHUB.integration.name, {
    ...detailRoutes(CONSOLE_GITHUB),
    'GET /api/triggers': { data: { triggers: [], stats: null } },
    'GET /api/agents/types': { data: [{ id: 'a1', name: 'Reviewer', mcp_tools: [] }] },
  }),
  play: press('Disconnect'),
};

/** Slack just after it was saved: the address still has to be verified in Slack. */
export const SlackWaiting: Story = at(CONSOLE_SLACK.integration.name, {
  ...detailRoutes(CONSOLE_SLACK),
  'GET /api/trigger-sources': { data: [sourceOf(CONSOLE_SLACK, NO_EVENTS)] },
});

/** A token without the scopes of two features. */
export const MissingScopes: Story = at(WARNED_GITLAB.integration.name, {
  ...detailRoutes(WARNED_GITLAB),
  'GET /api/trigger-sources': { data: [sourceOf(WARNED_GITLAB, NO_EVENTS)] },
});

/** Tools and no events: nothing waits for a first delivery. */
const SERVICENOW = fromForm('servicenow');
export const ServiceNow: Story = at(SERVICENOW.integration.name, detailRoutes(SERVICENOW));

/** The triggers on its events are no part of it, and stay. */
export const ServiceNowDisconnect: Story = {
  ...at(SERVICENOW.integration.name, {
    ...detailRoutes(SERVICENOW),
    'GET /api/triggers': { data: { triggers: [], stats: null } },
    'GET /api/agents/types': { data: [] },
  }),
  play: press('Disconnect'),
};

const ATLASSIAN = fromForm('atlassian');

export const DeliveryRefused: Story = at(ATLASSIAN.integration.name, {
  ...detailRoutes(ATLASSIAN),
  'GET /api/trigger-sources': {
    data: [
      sourceOf(ATLASSIAN, {
        ...NO_EVENTS,
        rejection_count: 3,
        last_rejection_at: new Date().toISOString(),
        last_rejection_reason: 'invalid signature',
      }),
    ],
  },
});

export const ReplaceClient: Story = {
  ...at(CONSOLE_SLACK.integration.name, detailRoutes(CONSOLE_SLACK)),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement.ownerDocument.body);
    await userEvent.click(await canvas.findByRole('button', { name: 'Replace credential' }));
    await userEvent.click(
      await canvas.findByRole('menuitem', { name: 'Replace client id and secret' }),
    );
  },
};

/** Slack, with three people matched by email. */
export const Slack: Story = at(SLACK.integration.name, detailRoutes(SLACK));

/** Nobody has linked an account. */
export const NobodyLinked: Story = at(
  GITHUB_NAME,
  detailRoutes(buildIntegration({ name: GITHUB_NAME, provider: 'github', linked: 0 })),
);

/** The signing secret is missing. */
export const NeedsSetup: Story = at(
  SLACK_NEEDS_SETUP.integration.name,
  detailRoutes(SLACK_NEEDS_SETUP),
);

/** The declared resource was refused. */
export const InvalidManifest: Story = at(
  GITHUB_NAME,
  detailRoutes(
    buildIntegration({ name: GITHUB_NAME, provider: 'github', fault: 'invalid_manifest' }),
  ),
);

/** The MCP server is unreachable. */
export const Failing: Story = at(
  GITHUB_NAME,
  detailRoutes(buildIntegration({ name: GITHUB_NAME, provider: 'github', fault: 'failing' })),
);

/** A reader without `identity:users:read`: the header, and a note in place of the table. */
export const NoPermissionToSeePeople: Story = at(GITHUB_NAME, {
  ...detailRoutes(GITHUB),
  'GET /api/integrations/:name/members': () => failure(403),
});

export const LoadError: Story = at(GITHUB_NAME, {
  'GET /api/integrations/:name': () => failure(503),
});

export const Loading: Story = at(GITHUB_NAME, {
  'GET /api/integrations/:name': () => new Promise<Response>(() => {}),
});

export const NotFound: Story = at(GITHUB_NAME, {
  'GET /api/integrations/:name': () => failure(404),
});

/** At a phone's width (360 px): the people as rows. */
export const Phone: Story = {
  ...GitHub,
  globals: PHONE.globals,
  parameters: { ...GitHub.parameters, ...PHONE.parameters },
};

export const ConsolePhone: Story = {
  ...Console,
  globals: PHONE.globals,
  parameters: { ...Console.parameters, ...PHONE.parameters },
};

/** At a tablet's width (768 px). */
export const Tablet: Story = {
  ...GitHub,
  globals: TABLET.globals,
  parameters: { ...GitHub.parameters, ...TABLET.parameters },
};
