import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import { Grid, Heading, Stack, TooltipProvider } from '@keelgate/hades';
import type { RunConfiguration } from '@keelgate/shared/api';
import {
  INSTRUCTIONS_CHANGE,
  MODEL_CHANGE,
  SKILLS_CHANGE,
} from '@keelgate/app/(dashboard)/agents/[slug]/_components/agent-versions-mock-data';
import {
  RUN_MEMORIES,
  UNDECIDED,
} from '@keelgate/app/(dashboard)/memory/_components/memory-mock-data';
import { ChatFrame } from '../../../../../_components/chat-frame';
import { RunProvider, useRunContext } from '../_context/run-context';
import { doneRun, runStory, type MockRun } from '../_lib/run-page-mock-data';
import { toRunView } from '../_lib/to-run-view';
import { RunRail } from './run-rail';
import { RunShell } from './run-shell';

/** What a run was started with: its configuration against the version before, and its memories. */
const meta: Meta = {
  title: 'Pages/Agents/Run/Started with',
  parameters: {
    layout: 'fullscreen',
    nextjs: {
      appDirectory: true,
      navigation: { pathname: '/agents/code-reviewer/runs/3f2c9a10-5b7e-4d21-9c8a-6e1f0b7d2a44' },
    },
  },
};

export default meta;
type Story = StoryObj;

const CONFIGURATION: RunConfiguration = {
  digest: 'd5',
  kept: true,
  instructions: INSTRUCTIONS_CHANGE.after!,
  model: 'anthropic/claude-sonnet-4-6',
  reasoning_effort: 'high',
  framework: 'claude-code',
  skills: [],
  before: {
    digest: 'd4',
    last_run_at: '2026-10-09T08:00:00Z',
    comparable: true,
    changes: [INSTRUCTIONS_CHANGE, MODEL_CHANGE, SKILLS_CHANGE],
  },
};

const startedWith = (id: string, over: Partial<MockRun>): MockRun => {
  const run = { ...doneRun(), ...over };
  run.body.data.id = id;
  run.body.agent_type = { ...run.body.agent_type, can_edit: true };
  return run;
};

const FULL = startedWith('3f2c9a10-5b7e-4d21-9c8a-6e1f0b7d2a44', {
  configuration: CONFIGURATION,
  memories: RUN_MEMORIES,
});

/** The run page with both parts in its details. */
export const Page: Story = {
  decorators: [
    (Story) => (
      <ChatFrame>
        <Story />
      </ChatFrame>
    ),
    ...runStory([FULL]),
  ],
  render: () => <RunShell slug="code-reviewer" runId={FULL.body.data.id} />,
};

/** Opens the run's details, which a narrow page keeps behind a button, then `line` of its set-up, and presses `name`. */
const press =
  (line: RegExp, name: string | RegExp): NonNullable<Story['play']> =>
  async ({ canvasElement }) => {
    const body = within(canvasElement.ownerDocument.body);
    await body.findAllByRole('button');
    const details = body.queryByRole('button', { name: /details/i });
    if (details) await userEvent.click(details);
    await userEvent.click(await body.findByRole('button', { name: line }));
    await userEvent.click(await body.findByRole('button', { name }));
  };

/** The memories as the run got them, those it found later, and the one it proposed. */
export const Memories: Story = { ...Page, play: press(/^Memories/, /^Started with/) };

const LATE = startedWith('5a7c1e2b-3a8c-4d21-8f7a-5b7e6e1f0b7d', {
  configuration: CONFIGURATION,
  memories: { memories: RUN_MEMORIES.memories.slice(0, 1), proposal: UNDECIDED },
});

/** Nobody decided within 30 days on what the run proposed. */
export const ProposalNotDecided: Story = {
  decorators: [
    (Story) => (
      <ChatFrame>
        <Story />
      </ChatFrame>
    ),
    ...runStory([LATE]),
  ],
  render: () => <RunShell slug="code-reviewer" runId={LATE.body.data.id} />,
  play: press(/^Memories/, /^Started with/),
};

const [GIVEN] = RUN_MEMORIES.memories;
const CHANGED = startedWith('9b1d0e6f-3a8c-4d21-8f7a-5b7e6e1f0b7d', {
  configuration: CONFIGURATION,
  memories: {
    memories: [
      { ...GIVEN!, changed_since: true, feedback: '', feedback_reason: '' },
      {
        ...GIVEN!,
        text: 'Route.Length returns metres since version 3.',
        version: 2,
        given: 'recall',
        feedback: 'wrong',
        feedback_reason: 'The test of version 4 still divides by 1000.',
      },
    ],
    proposal: null,
  },
});

/** A person changed a memory while the run worked: the run read both texts, and spoke of the later one. */
export const MemoryChangedMeanwhile: Story = {
  decorators: [
    (Story) => (
      <ChatFrame>
        <Story />
      </ChatFrame>
    ),
    ...runStory([CHANGED]),
  ],
  render: () => <RunShell slug="code-reviewer" runId={CHANGED.body.data.id} />,
  play: press(/^Memories/, /^Started with/),
};

/** What is different from the version before. */
export const Changes: Story = { ...Page, play: press(/^Version/, 'Show what changed') };

/** "Save as case": the form with the run's first message, for the person to edit. */
export const SaveAsCase: Story = {
  ...Page,
  play: async ({ canvasElement }) => {
    const body = within(canvasElement.ownerDocument.body);
    await userEvent.click(await body.findByRole('button', { name: 'Save as case' }));
  },
};

const STATES = [
  {
    label: 'First version',
    run: startedWith('first', { configuration: { ...CONFIGURATION, before: null } }),
  },
  {
    label: 'Not kept',
    run: startedWith('not-kept', {
      configuration: {
        ...CONFIGURATION,
        kept: false,
        model: '',
        framework: '',
        reasoning_effort: '',
        before: { ...CONFIGURATION.before!, comparable: false, changes: [] },
      },
    }),
  },
  {
    label: 'Only a proposal',
    run: startedWith('proposal', { memories: { ...RUN_MEMORIES, memories: [] } }),
  },
  { label: 'Nothing to show', run: startedWith('nothing', {}) },
];

function Rail() {
  return <RunRail run={toRunView(useRunContext())} />;
}

/** The rail for a first version, content that was not kept, a proposal alone, and nothing. */
export const States: Story = {
  decorators: runStory(STATES.map((s) => s.run)),
  render: () => (
    <TooltipProvider>
      <Stack padding="loose" minHeight="screen" style={{ background: 'var(--color-background)' }}>
        <Grid
          gapX="spacious"
          gapY="loose"
          style={{ gridTemplateColumns: 'repeat(4, 320px)', alignItems: 'start' }}
        >
          {STATES.map((s) => (
            <Stack key={s.label} gap="snug">
              <Heading variant="subsection">{s.label}</Heading>
              <RunProvider slug="code-reviewer" runId={s.run.body.data.id}>
                <Rail />
              </RunProvider>
            </Stack>
          ))}
        </Grid>
      </Stack>
    </TooltipProvider>
  ),
};
