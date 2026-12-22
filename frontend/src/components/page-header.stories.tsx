import type { Meta, StoryObj } from '@storybook/react';
import { Button, Icon } from '@keelgate/hades';
import { AgentAvatar } from './agent-avatar';
import { PageHeader } from './page-header';
import { StatusBadge } from './status-badge';
import { PHONE, TABLET } from './story-viewports';

/**
 * PageHeader
 *
 * What every dashboard page opens with: title, one sentence, and at most one primary action, plus
 * for a record its mark, status and identity facts. The actions sit beside the title from `lg` and
 * form their own row under the text below it; on a phone the primary action comes first and grows.
 */
const meta: Meta<typeof PageHeader> = {
  title: 'App/Molecules/PageHeader',
  component: PageHeader,
  tags: ['autodocs'],
  parameters: { layout: 'padded' },
  args: {
    title: 'Agents',
    description: 'Manage agent definitions and start runs.',
    actions: (
      <Button variant="outline">
        <Icon name="play" size="xs" />
        New run
      </Button>
    ),
    primaryAction: (
      <Button>
        <Icon name="plus" size="xs" />
        New agent
      </Button>
    ),
  },
};
export default meta;
type Story = StoryObj<typeof PageHeader>;

export const Default: Story = {};

export const TitleOnly: Story = {
  args: { description: undefined, actions: undefined, primaryAction: undefined },
};

/** A longer explanation waits behind the "About" button beside the title. */
export const WithAbout: Story = {
  args: {
    title: 'Grants',
    description: 'Scopes given directly to one principal.',
    about:
      'Grants give scopes to one principal. Unlike roles, which map sign-in claims to scopes, they apply however the principal signs in. Grants of agents, triggers and tokens are managed where those are.',
    actions: undefined,
    primaryAction: <Button>Create grant</Button>,
  },
};

const facts = [
  {
    label: 'Agent ID',
    icon: 'bot',
    value: 'agent:tenant-8f3a21/code-reviewer',
    mono: true,
    copy: 'agent:tenant-8f3a21/code-reviewer',
  },
  { label: 'Owner', icon: 'user', value: 'Maya Chen' },
  { label: 'Model', icon: 'sparkles', value: 'claude-sonnet-4-6' },
] as const;

export const DetailPage: Story = {
  args: {
    title: 'code-reviewer',
    description: 'Reviews pull requests and leaves comments on the lines it questions.',
    leading: <AgentAvatar slug="code-reviewer" size={40} />,
    status: <StatusBadge status="healthy" label="Active" />,
    facts: [...facts],
    primaryAction: <Button>New run</Button>,
    actions: <Button variant="outline">Edit</Button>,
  },
};

export const LongText: Story = {
  args: {
    title: 'constellation-kubernetes-cluster-eu-west-production-incident-responder',
    facts: [
      {
        label: 'Agent ID',
        value:
          'agent:engineering-platform-eu-west-production/constellation-kubernetes-incident-responder',
        mono: true,
        copy: 'agent:engineering-platform-eu-west-production/constellation-kubernetes-incident-responder',
      },
    ],
    about: 'A record with a very long name, to show that nothing scrolls sideways.',
  },
};

export const LongDescription: Story = {
  args: {
    title: 'Environments',
    description:
      'An environment is a sandbox an agent can run in: a sandbox image, a size, and the egress hosts and connections agents get with it. Attach environments to an agent on its configuration page.',
  },
};

export const Phone: Story = {
  ...PHONE,
  args: DetailPage.args ?? {},
  parameters: { ...PHONE.parameters, layout: 'padded' },
};

export const Tablet: Story = {
  ...TABLET,
  parameters: { ...TABLET.parameters, layout: 'fullscreen' },
};
