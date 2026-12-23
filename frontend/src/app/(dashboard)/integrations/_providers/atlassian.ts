import { printableSecretProblem, type ProviderGuide } from './types';

export const ATLASSIAN_GUIDE: ProviderGuide = {
  provider: 'atlassian',
  summary: 'Jira issues and comments start agents, which can use Jira and Confluence.',
  steps: [
    {
      text: 'In Atlassian Administration, create a service account with access to Jira and Confluence, and an API key for it. Give the key read:jira-work, write:jira-work, the agent-interface scopes of Jira and Confluence, search:rovo:agent-interface and, for account linking, read:jira-user.',
      link: {
        label: 'API keys for service accounts',
        href: 'https://support.atlassian.com/user-management/docs/manage-api-tokens-for-service-accounts/',
      },
    },
    {
      text: 'Under Connectors, Atlassian MCP server, on the Authentication tab, turn on Allow API token authentication. Without it every tool call is refused.',
      link: { label: 'Atlassian Administration', href: 'https://admin.atlassian.com' },
    },
    {
      text: 'In Jira, under Settings, System, WebHooks, add a webhook with this address, a secret of at least 16 characters, and the issue and comment events.',
      copy: { label: 'Webhook URL', value: 'webhook_url' },
      link: {
        label: 'Webhooks in Jira',
        href: 'https://developer.atlassian.com/cloud/jira/platform/webhooks/',
      },
    },
    {
      text: 'For account linking, create an OAuth 2.0 (3LO) app with the scope read:me and this callback URL, and turn on sharing under Distribution.',
      copy: { label: 'Callback URL', value: 'callback_url' },
      link: {
        label: 'Developer console',
        href: 'https://developer.atlassian.com/console/myapps/',
      },
      linking: true,
    },
  ],
  account: {
    name: 'site',
    label: 'Site',
    hint: 'The address of the site, such as acme.atlassian.net.',
    read: (typed) => {
      const host = typed
        .trim()
        .toLowerCase()
        .replace(/^https:\/\//, '')
        .replace(/\/$/, '');
      return host.length <= 253 &&
        /^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$/.test(host)
        ? host
        : null;
    },
    problem: 'Enter the host of the site, such as acme.atlassian.net.',
  },
  token: { label: 'API key', hint: 'The key of the service account.', replace: 'Replace API key' },
  secret: {
    label: 'Webhook secret',
    hint: 'The secret you set on the Jira webhook.',
    replace: 'Replace webhook secret',
    problem: printableSecretProblem,
  },
  client: { id: 'Client ID', secret: 'Client secret' },
  feedback: false,
  settingsLabel: 'Atlassian Administration',
  leftBehind: 'The service account, its key and the webhook stay in Atlassian.',
  refusals: {
    'site.not_found': 'No Atlassian site answers at this address.',
    'token.different_account': 'This key does not reach the site of this integration.',
  },
};
