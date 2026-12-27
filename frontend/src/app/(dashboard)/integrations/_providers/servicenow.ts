import type { ProviderGuide } from './types';

export const SERVICENOW_GUIDE: ProviderGuide = {
  provider: 'servicenow',
  summary:
    'Agents read incidents, changes and problems, add work notes, and set state and assignment.',
  steps: [
    {
      text: 'In ServiceNow, create a user for the agents, with only the roles their work needs. Everything they do carries this user’s name, and ServiceNow lets them do no more than it may.',
    },
    {
      text: 'Open System OAuth, Application Registry, and create a client for inbound requests with the grant type client credentials. Set the user of the first step as its OAuth Application User.',
      link: {
        label: 'OAuth Application User',
        href: 'https://www.servicenow.com/docs/bundle/yokohama-platform-security/page/integrate/authentication/task/add-oauth-application-user.html',
      },
    },
    {
      text: 'Some releases have this grant turned off. If the test below refuses the client, look for the system property glide.oauth.inbound.client.credential.grant_type.enabled and set it to true.',
    },
    {
      text: 'Events come another way: create a webhook trigger with the ServiceNow template. Then set the system property agents.user to the user of the first step, so that a change by an agent starts no agent.',
    },
  ],
  account: {
    name: 'site',
    label: 'Instance',
    hint: 'The address of the instance, such as acme.service-now.com.',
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
    problem: 'Enter the host of the instance, such as acme.service-now.com.',
  },
  token: {
    label: 'Client secret',
    hint: 'The secret of the OAuth client.',
    replace: 'Replace client id and secret',
  },
  client: { id: 'Client ID', secret: 'Client secret' },
  clientSignsIn: true,
  toolsNote:
    'Agents get each tool only when it is granted to them: reading, notes, state, assignment.',
  feedback: false,
  settingsLabel: 'ServiceNow',
  leftBehind: 'The OAuth client and its user stay in ServiceNow.',
  refusals: {
    'site.not_found': 'No ServiceNow instance answers at this address.',
    'site.unreachable':
      'ServiceNow did not answer as expected. Check the address. A developer instance that sleeps has to be woken first.',
    'token.invalid_credential':
      'ServiceNow refused this client. Check its id and secret, its user, and that the grant is turned on.',
  },
};
