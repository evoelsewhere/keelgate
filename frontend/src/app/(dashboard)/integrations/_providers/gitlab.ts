import type { ProviderGuide } from './types';

export const GITLAB_GUIDE: ProviderGuide = {
  provider: 'gitlab',
  summary: 'Issues, merge requests, comments and pushes of a group start agents.',
  steps: [
    {
      text: 'In the group, create a service account with a role such as Developer, and a token for it with the scopes api, read_repository, write_repository and mcp. On GitLab.com a group Owner creates this token through the API.',
      link: {
        label: 'Service accounts in GitLab',
        href: 'https://docs.gitlab.com/user/profile/service_accounts/',
      },
    },
    {
      text: 'Add a webhook with this address and a signing token, which starts with whsec_. Turn on issue, merge request, comment and push events. A Premium or Ultimate group takes one group webhook. A Free group takes the same webhook in each project.',
      copy: { label: 'Webhook URL', value: 'webhook_url' },
      link: {
        label: 'Webhooks in GitLab',
        href: 'https://docs.gitlab.com/user/project/integrations/webhooks/',
      },
    },
    {
      text: 'For account linking, create an OAuth application with the scope read_user and this redirect URI.',
      copy: { label: 'Redirect URI', value: 'callback_url' },
      link: {
        label: 'OAuth applications in GitLab',
        href: 'https://docs.gitlab.com/integration/oauth_provider/',
      },
      linking: true,
    },
  ],
  account: {
    name: 'group',
    label: 'Group path',
    hint: 'The full path of the group, as in acme/platform.',
    read: (typed) => {
      const path = typed.trim().replace(/^\/+|\/+$/g, '');
      return path.length <= 255 && /^[A-Za-z0-9_.-]+(\/[A-Za-z0-9_.-]+)*$/.test(path) ? path : null;
    },
    problem: 'Enter the path as it shows in the address of the group, such as acme/platform.',
  },
  selfHosted: true,
  token: {
    label: 'Service account token',
    hint: 'The token of the service account.',
    replace: 'Replace token',
  },
  secret: {
    label: 'Webhook signing token',
    hint: 'The token you set on the webhook. It starts with whsec_.',
    replace: 'Replace signing token',
    problem: (value) =>
      /^whsec_[\x21-\x7e]{10,250}$/.test(value)
        ? null
        : 'The signing token starts with whsec_. A secret token is not one.',
  },
  client: { id: 'Application ID', secret: 'Application secret' },
  feedback: false,
  settingsLabel: 'The group on GitLab',
  leftBehind: 'The service account, its token and the webhooks stay in GitLab.',
  refusals: {
    'group.not_found': 'The token finds no group at this path.',
    'token.different_account': 'This token does not reach the group of this integration.',
  },
};
