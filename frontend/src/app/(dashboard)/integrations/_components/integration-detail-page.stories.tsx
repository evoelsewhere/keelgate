import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { dashboardPage } from '@keelgate/storybook/dashboard-frame';
import type { MockRoutes } from '@keelgate/storybook/mock-api';
import { IntegrationDetailPage } from './integration-detail-page';
import {
  CONNECTING_GITHUB,
  CONSOLE_GITHUB,
  GITHUB,
  SLACK,
  SLACK_NEEDS_SETUP,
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
