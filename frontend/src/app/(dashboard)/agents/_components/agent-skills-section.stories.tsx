'use client';

/** @tier 3 — agents-scoped. "Skills and plugins" of an agent, its repository setting and the defaults. */

import { useState } from 'react';
import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { Stack } from '@keelgate/hades';
import { PHONE } from '@keelgate/components/story-viewports';
import { dashboardPage, sessionRoutes, ALL_NAV_SCOPES } from '@keelgate/storybook/dashboard-frame';
import type { AgentFramework, SkillBundle } from '@keelgate/shared/api';
import { BUNDLE_FIXTURES } from '../../catalogs/_components/bundle-story-fixtures';
import { BUNDLE_PLUGIN } from '../../catalogs/_components/plugin-story-fixtures';
import { AgentSkillsSection } from './agent-skills-section';
import { AgentDefaultsButton, RepositoryContentSetting } from './repository-content';

const WITH_PLUGIN: SkillBundle[] = BUNDLE_FIXTURES.map((b, i) =>
  i === 0
    ? {
        ...b,
        plugins: [
          {
            ...BUNDLE_PLUGIN,
            uses: { ...BUNDLE_PLUGIN.uses, opencode: ['4 hooks'] },
            servers: [
              { name: 'linear', state: 'connected', server: 'linear' },
              { name: 'tracker', state: 'not_connected' },
            ],
          },
        ],
      }
    : b,
);

function Section({
  framework = 'claude-code',
  readOnly = false,
  value = null,
}: {
  framework?: AgentFramework;
  readOnly?: boolean;
  value?: boolean | null;
}) {
  const [assigned, setAssigned] = useState([WITH_PLUGIN[0]!.slug]);
  const [repository, setRepository] = useState(value);
  return (
    <Stack padding="comfortable" gap="relaxed" maxWidth="document" align="stretch">
      <AgentSkillsSection
        bundles={WITH_PLUGIN}
        assigned={assigned}
        readOnly={readOnly}
        canCreate
        onChange={setAssigned}
        framework={framework}
        tools={{ grants: ['mcp:github:repo:use'], servers: ['github', 'linear'] }}
      />
      <RepositoryContentSetting
        value={repository}
        framework={framework}
        readOnly={readOnly}
        onChange={setRepository}
      />
    </Stack>
  );
}

const meta: Meta<typeof Section> = {
  title: 'Pages/Agents/Skills and plugins',
  component: Section,
  parameters: { layout: 'fullscreen', nextjs: { appDirectory: true } },
  decorators: [
    (Story, context) =>
      dashboardPage({
        ...sessionRoutes(
          context.parameters.readOnly
            ? ALL_NAV_SCOPES.filter((s) => !s.startsWith('agents'))
            : [...ALL_NAV_SCOPES, 'agents:types:write'],
        ),
        'GET /api/agent-defaults': () =>
          context.parameters.defaults === 'error'
            ? new Response(null, { status: 500 })
            : {
                data: {
                  repository_content: true,
                  updated_by_name: 'Dana Admin',
                  updated_at: '2026-12-20T09:30:00Z',
                },
              },
      })(Story, context),
  ],
};
export default meta;
type Story = StoryObj<typeof Section>;

export const ClaudeCode: Story = {};
export const Codex: Story = { args: { framework: 'codex' } };
export const RepositoryOff: Story = { args: { value: false } };
export const ReadOnly: Story = { args: { readOnly: true } };
export const Phone: Story = { args: { framework: 'opencode' }, ...PHONE };

function Defaults() {
  return (
    <Stack direction="horizontal" padding="comfortable">
      <AgentDefaultsButton />
    </Stack>
  );
}

const openDefaults: Story['play'] = async ({ canvasElement }) => {
  await userEvent.click(await within(canvasElement).findByRole('button', { name: 'Defaults' }));
};

export const OrganizationDefaults: Story = { render: () => <Defaults />, play: openDefaults };
export const DefaultsReadOnly: Story = {
  render: () => <Defaults />,
  play: openDefaults,
  parameters: { readOnly: true },
};
export const DefaultsDidNotLoad: Story = {
  render: () => <Defaults />,
  play: openDefaults,
  parameters: { defaults: 'error' },
};
