import { printableSecretProblem, type ProviderGuide } from './types';

export const PLANE_GUIDE: ProviderGuide = {
  provider: 'plane',
  summary: 'Work items and their comments start agents.',
  steps: [
    {
      text: 'In the workspace settings, create a workspace API token.',
      link: {
        label: 'API tokens in Plane',
        href: 'https://developers.plane.so/api-reference/introduction',
      },
    },
    {
      text: 'Under Workspace settings, Webhooks, add a webhook with this address. Copy the secret Plane shows for it.',
      copy: { label: 'Webhook URL', value: 'webhook_url' },
      link: {
        label: 'Webhooks in Plane',
        href: 'https://developers.plane.so/dev-tools/intro-webhooks',
      },
    },
    {
      text: 'For account linking, create an OAuth app with the scope profile:read and this redirect URI. The Community Edition has no OAuth apps.',
      copy: { label: 'Redirect URI', value: 'callback_url' },
      link: {
        label: 'OAuth apps in Plane',
        href: 'https://developers.plane.so/dev-tools/build-plane-app/overview',
      },
      linking: true,
    },
  ],
  account: {
    name: 'workspace',
    label: 'Workspace slug',
    hint: 'The part after the host in the address of the workspace.',
    read: (typed) => {
      const slug = typed.trim();
      return /^[a-z0-9][a-z0-9_-]{0,47}$/.test(slug) ? slug : null;
    },
    problem: 'Enter the slug as it shows in the address: lower-case letters, digits, - and _.',
  },
  selfHosted: true,
  token: { label: 'API token', hint: 'A workspace API token.', replace: 'Replace token' },
  secret: {
    label: 'Webhook secret',
    hint: 'The secret Plane shows for the webhook.',
    replace: 'Replace webhook secret',
    problem: printableSecretProblem,
  },
  client: { id: 'Client ID', secret: 'Client secret' },
  toolsNote: 'The Community Edition of Plane has no tools: turn this off there.',
  feedback: false,
  settingsLabel: 'Workspace settings on Plane',
  leftBehind: 'The token and the webhook stay in Plane.',
  refusals: {
    // Plane answers the same for both.
    'token.invalid_credential':
      'Plane refused the token for this workspace. Check the token and the workspace slug.',
    'token.different_account': 'This token is of another Plane workspace.',
  },
};
