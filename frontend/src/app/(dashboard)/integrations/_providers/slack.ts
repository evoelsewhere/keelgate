import type { ProviderGuide } from './types';

export const SLACK_GUIDE: ProviderGuide = {
  provider: 'slack',
  summary: 'Mentions and direct messages start agents, which answer in Slack.',
  steps: [
    {
      text: 'Create the app from the prepared link. It already has the name, the permissions, the events and both addresses. Then install it in your workspace.',
      createApp: true,
    },
    {
      text: 'In the app, copy the Signing Secret from Basic Information and the Bot User OAuth Token from OAuth & Permissions. For account linking, also copy the Client ID and Client Secret.',
      link: { label: 'Your apps on Slack', href: 'https://api.slack.com/apps' },
    },
    {
      text: 'Save here. Then verify the request URL in Slack: the next page says where.',
    },
  ],
  token: {
    label: 'Bot User OAuth Token',
    hint: 'Starts with xoxb-.',
    replace: 'Replace bot token',
  },
  secret: {
    label: 'Signing Secret',
    hint: '32 characters, from Basic Information.',
    replace: 'Replace signing secret',
    problem: (value) =>
      /^[0-9a-fA-F]{32}$/.test(value)
        ? null
        : 'The signing secret is 32 characters, digits and the letters a to f.',
  },
  client: { id: 'Client ID', secret: 'Client Secret' },
  feedback: true,
  settingsLabel: 'Your apps on Slack',
  leftBehind: 'The app stays in your Slack workspace.',
  refusals: {
    'token.wrong_kind':
      'This is not a bot token. Copy the Bot User OAuth Token, which starts with xoxb-.',
    'token.invalid_credential': 'Slack refused this token. Copy it again from the app.',
    'token.different_account': 'This token is of another Slack workspace.',
  },
};
