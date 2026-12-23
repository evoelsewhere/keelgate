import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { MOCK_USER, dashboardPage } from '@keelgate/storybook/dashboard-frame';
import type { MockRoutes } from '@keelgate/storybook/mock-api';
import type { IntegrationLink } from '@keelgate/shared/api';
import ProfileLoading from '../loading';
import { ProfilePage } from './profile-page';
import {
  EXPLAIN,
  EXPLAIN_EMPTY,
  EXPLAIN_FAILED,
  LINKS,
  LINKS_MATCHED_BY_EMAIL,
  LINKS_NONE,
  PERSON,
  TOKENS_EMPTY,
  TOKENS_FAILED,
  TOKENS_OK,
} from './profile-mock-data';

/** The linked accounts routes of the BFF, answering the list with `links`. */
function linkRoutes(links: IntegrationLink[]): MockRoutes {
  return {
    'GET /api/integration-links': { data: links },
    // The sign-in is the outside system's page; the story comes back as the callback does.
    'POST /api/integrations/:name/link/start': () => ({
      data: {
        authorize_url: `${window.location.origin}${window.location.pathname}?id=pages-profile--just-linked&viewMode=story`,
      },
    }),
    'DELETE /api/integrations/:name/link': () => new Response(null, { status: 204 }),
  };
}

const withLinks = (links: IntegrationLink[], routes: MockRoutes = {}) => ({
  decorators: [dashboardPage({ ...linkRoutes(links), ...routes })],
});

/** The signed-in person, their linked accounts, their permissions and their API keys. */
const meta: Meta<typeof ProfilePage> = {
  title: 'Pages/Profile',
  component: ProfilePage,
  parameters: {
    layout: 'fullscreen',
    nextjs: { appDirectory: true, navigation: { pathname: '/profile' } },
  },
  args: { ...PERSON, explain: { ok: true, data: EXPLAIN }, tokens: TOKENS_OK },
};

export default meta;
type Story = StoryObj<typeof ProfilePage>;

/** One account linked, one not. */
export const Default: Story = withLinks(LINKS);

/** The Slack sign-in is being opened. */
export const Linking: Story = {
  ...withLinks(LINKS, { 'POST /api/integrations/:name/link/start': () => new Promise(() => {}) }),
  play: async ({ canvasElement }) => {
    await userEvent.click(
      await within(canvasElement).findByRole('button', {
        name: 'Link Slack account in Engineering',
      }),
    );
  },
};

/** Slack matches the person by email until they link. */
export const MatchedByEmail: Story = withLinks(LINKS_MATCHED_BY_EMAIL);

/** A new person: nothing linked, no permissions, no API keys. */
export const Empty: Story = {
  ...withLinks(LINKS_NONE),
  args: { explain: { ok: true, data: EXPLAIN_EMPTY }, tokens: TOKENS_EMPTY },
};

/** No integration in the tenant supports linking. */
export const NoIntegrations: Story = withLinks([]);

/** The person has just come back from a sign-in that linked their account. */
export const JustLinked: Story = {
  ...withLinks(LINKS),
  args: { notice: { linked: 'github-example-org' } },
};

/** The sign-in came back with an account another person has linked. */
export const LinkFailed: Story = {
  ...withLinks(LINKS),
  args: { notice: { error: 'account_already_linked' } },
};

/** The confirmation before a link is removed. */
export const UnlinkConfirm: Story = {
  ...withLinks(LINKS),
  play: async ({ canvasElement }) => {
    await userEvent.click(
      await within(canvasElement).findByRole('button', { name: /^Unlink GitHub/ }),
    );
  },
};

/** The linked accounts could not be read. */
export const LinkedAccountsUnavailable: Story = {
  decorators: [
    dashboardPage({ 'GET /api/integration-links': () => new Response(null, { status: 503 }) }),
  ],
};

/** Identity is unavailable: the header shows the name and email the session holds. */
export const IdentityUnavailable: Story = {
  ...withLinks(LINKS),
  args: { name: MOCK_USER.name, email: MOCK_USER.email },
};

/** The roles and grants could not be read: the session's own permissions are listed. */
export const PermissionsUnavailable: Story = {
  ...withLinks(LINKS),
  args: { explain: EXPLAIN_FAILED },
};

/** The API keys could not be read: only their section says so. */
export const ApiKeysUnavailable: Story = {
  ...withLinks(LINKS),
  args: { tokens: TOKENS_FAILED },
};

/** A name, an e-mail address, a workspace, keys and resources longer than a phone is wide. */
export const LongNames: Story = {
  ...withLinks(
    LINKS_MATCHED_BY_EMAIL.map((link) => ({
      ...link,
      display_name: 'example-organisation-open-source-and-community-repositories',
      ...(link.external_display_name && {
        external_display_name: 'bartholomew-maximilian-van-der-westhuizen-oyelaran',
      }),
    })),
  ),
  args: {
    name: 'Bartholomew Maximilian van der Westhuizen-Oyelaran',
    email: 'bartholomew.maximilian.van.der.westhuizen@engineering-platform.example.com',
    principalId: 'usr_42b7e9c1d8a34f0fbc1a2e9d7c5b6a41',
    tokens: {
      ok: true,
      tokens: TOKENS_OK.ok
        ? TOKENS_OK.tokens.map((key, i) =>
            i === 0
              ? { ...key, name: 'platform-engineering-code-review-bot-production-eu-west-1' }
              : key,
          )
        : [],
    },
  },
};

export const Loading: Story = { ...withLinks([]), render: () => <ProfileLoading /> };
