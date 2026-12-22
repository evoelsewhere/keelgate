import type { Meta, StoryObj } from '@storybook/react';
import { Grid, Stack, Text } from '@keelgate/hades';
import { RUN_STATE_DISPLAY } from './run-state';
import { AgentAvatar } from './agent-avatar';
import { RUN_AVATAR_STATE, type AgentAvatarState } from './agent-avatar-look';

/**
 * AgentAvatar
 *
 * An agent as a small object character. Its slug decides the shape and the colour, so an agent looks
 * the same on every page. Still by default; `live` moves it, and so does the pointer.
 */
const meta: Meta<typeof AgentAvatar> = {
  title: 'App/Shared/AgentAvatar',
  component: AgentAvatar,
  tags: ['autodocs'],
  args: { slug: 'code-reviewer', size: 64 },
};
export default meta;
type Story = StoryObj<typeof AgentAvatar>;

export const Default: Story = {};

export const Live: Story = { args: { live: true, state: 'working', size: 96 } };

const STATES: AgentAvatarState[] = ['idle', 'thinking', 'working', 'waiting', 'blocked', 'done'];

/** Every pose, still above and moving below. The status text always stands beside the avatar. */
export const States: Story = {
  render: ({ slug }) => (
    <Stack gap="relaxed">
      {[false, true].map((live) => (
        <Grid key={String(live)} cols={{ base: 3, sm: 6 }} gap="comfortable">
          {STATES.map((state) => (
            <Stack key={state} align="center" gap="snug">
              <AgentAvatar slug={slug} size={64} state={state} live={live} />
              <Text size="caption" color="muted">
                {state}
              </Text>
            </Stack>
          ))}
        </Grid>
      ))}
    </Stack>
  ),
};

/** The pose each run state maps to, beside the text that says it. */
export const RunStates: Story = {
  render: ({ slug }) => (
    <Stack gap="cozy">
      {Object.entries(RUN_AVATAR_STATE).map(([run, state]) => (
        <Stack key={run} direction="horizontal" align="center" gap="cozy">
          <AgentAvatar slug={slug} size={32} state={state} />
          <Text size="supporting">{RUN_STATE_DISPLAY[run]?.label}</Text>
          <Text size="caption" color="subtle" mono>
            {run} → {state}
          </Text>
        </Stack>
      ))}
    </Stack>
  ),
};

const SLUGS = `code-reviewer coder security-reviewer triage-bot release-notes incident-scribe
dependency-updater flaky-test-hunter cost-watcher docs-writer api-linter changelog-curator
migration-planner on-call-helper data-analyst accessibility-auditor test-author sql-tuner
schema-guard infra-planner support-drafter log-reader perf-profiler translator`.split(/\s+/);

/** Two dozen agents: enough to see how often two look alike. */
export const ManyAgents: Story = {
  render: () => (
    <Grid cols={{ base: 2, sm: 4 }} gap="comfortable">
      {SLUGS.map((slug) => (
        <Stack key={slug} direction="horizontal" align="center" gap="snug" minWidth="none">
          <AgentAvatar slug={slug} size={32} />
          <Text size="caption" mono truncate title={slug}>
            {slug}
          </Text>
        </Stack>
      ))}
    </Grid>
  ),
};

/** The sizes the pages use, from a badge to the agent's own header. */
export const Sizes: Story = {
  render: () => (
    <Stack gap="comfortable">
      {SLUGS.slice(0, 8).map((slug) => (
        <Stack key={slug} direction="horizontal" align="center" gap="comfortable">
          {[16, 20, 24, 32, 48].map((size) => (
            <AgentAvatar key={size} slug={slug} size={size} />
          ))}
        </Stack>
      ))}
    </Stack>
  ),
};
