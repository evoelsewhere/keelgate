import type { Meta, StoryObj } from '@storybook/react';
import { userEvent, within } from 'storybook/test';
import {
  BUDGETS,
  budgetRun,
  chainedRun,
  doneRun,
  eventStartedRun,
  failedRun,
  joinedByPersonRun,
  pausedRun,
  queuedRun,
  recordDeleted,
  rerunRun,
  runStory,
  runningRun,
  setupRun,
  startingRun,
  unreadRunStory,
  waitingRun,
} from '../_lib/run-page-mock-data';
import { ChatFrame } from '../../../../../_components/chat-frame';
import { builderRun, longRun, programRun } from '../_lib/run-work-mock-data';
import { RunShell } from './run-shell';

/**
 * The run page: runs on the left, the run in the middle as its result, activity and changes, with the
 * composer at the foot of a live one, and the run's details on the right. Each story serves the run and
 * its recorded events through the mock BFF, as on a reload.
 */
const meta: Meta<typeof RunShell> = {
  title: 'Pages/Agents/Run',
  component: RunShell,
  parameters: {
    layout: 'fullscreen',
    nextjs: {
      appDirectory: true,
      navigation: { pathname: '/agents/code-reviewer/runs/3f2c9a10-5b7e-4d21-9c8a-6e1f0b7d2a44' },
    },
  },
};

export default meta;
type Story = StoryObj<typeof RunShell>;

const args = (run: ReturnType<typeof runningRun>) => ({
  slug: run.body.agent_type.slug ?? 'code-reviewer',
  runId: run.body.data.id,
});

/** The address of the page, which holds the tab, the filter and the open file. */
const place = (query: Record<string, string>) => ({
  nextjs: {
    appDirectory: true,
    navigation: { pathname: '/agents/builder/runs/9b1d7c40-2e5a-4c1f-8a77-0f5e2b6d3c11', query },
  },
});

/** A finished run opens on its answer, with what it changed, whom it handed on to and what went wrong. */
export const Result: Story = { args: args(builderRun()), decorators: runStory([builderRun()]) };

/** What it did, in groups by its plan. A message stands between them, a subagent's calls inside theirs. */
export const Activity: Story = { ...Result, parameters: place({ tab: 'activity' }) };

/** Only what went wrong, as the link of the result opens it. */
export const ActivityProblems: Story = {
  ...Result,
  parameters: place({ tab: 'activity', show: 'problems' }),
};

/** The files it edited, each once with its diffs. */
export const Changes: Story = { ...Result, parameters: place({ tab: 'changes' }) };

/** Stopped by a person: the result says so before the agent's last words. */
export const Stopped: Story = {
  args: args(builderRun({ state: 'terminated' })),
  decorators: runStory([builderRun({ state: 'terminated' })]),
};

/** A program that Evo ran opens to its code and to the calls it made. */
export const Program: Story = {
  args: args(programRun()),
  decorators: runStory([programRun()]),
  parameters: place({ tab: 'activity' }),
  play: async ({ canvasElement }) => {
    const line = await within(canvasElement).findByRole('button', { name: /Program Replace/ });
    await userEvent.click(line);
  },
};

/** A thousand calls: a run that is over shows the outline of its groups. */
export const Long: Story = {
  args: args(longRun(1000)),
  decorators: runStory([longRun(1000)]),
  parameters: place({ tab: 'activity' }),
};

/** A thousand calls of a run at work, all in view, followed at the foot. */
export const LongAtWork: Story = {
  args: args(longRun(1000, 'active')),
  decorators: runStory([longRun(1000, 'active')]),
};

/** Mid-run: a GitHub mention has joined the working run. */
export const Running: Story = { args: args(runningRun()), decorators: runStory([runningRun()]) };

/**
 * A comment joined the run from a person the GitHub Integration matched: the message names them
 * like the first one, "Maya Chen (pat-reviewer)", and they join the People list.
 */
export const JoinedByPerson: Story = {
  args: args(joinedByPersonRun()),
  decorators: runStory([joinedByPersonRun()]),
};

/** Opened from the Runs page: the back link returns there. */
export const FromRunsPage: Story = {
  args: args(runningRun()),
  decorators: runStory([runningRun()]),
  parameters: {
    nextjs: {
      appDirectory: true,
      navigation: {
        pathname: '/agents/code-reviewer/runs/3f2c9a10-5b7e-4d21-9c8a-6e1f0b7d2a44',
        query: { from: 'runs' },
      },
    },
  },
};

/** Queued: the header says that it waits for memory, what it needs, who holds it and its place. */
export const Queued: Story = { args: args(queuedRun()), decorators: runStory([queuedRun()]) };

/** Before the agent's first step: under the task, how far the run is on its way to work. */
export const Starting: Story = { args: args(startingRun()), decorators: runStory([startingRun()]) };

/** Queued behind the limit of its agent. */
export const QueuedForItsAgent: Story = {
  args: args(queuedRun()),
  decorators: runStory([
    queuedRun({ reason: 'agent_limit', running: 2, limit: 2, place: 1, needed_bytes: 0 }),
  ]),
};

/** Queued behind work that the reader may not see. */
export const QueuedBehindOthers: Story = {
  args: args(queuedRun()),
  decorators: runStory([
    queuedRun({ held_by: [], held_by_others: true, others_ahead: true, place: 1 }),
  ]),
};

/** New runs are paused: the line stands over the page, whose composer stays in view. */
export const Paused: Story = {
  args: args(pausedRun()),
  decorators: [
    (Story) => (
      <ChatFrame>
        <Story />
      </ChatFrame>
    ),
    ...runStory([pausedRun()]),
  ],
};

/** The agent waits for an answer: the composer says so, and takes the focus on a wide screen. */
export const Waiting: Story = { args: args(waitingRun()), decorators: runStory([waitingRun()]) };

/** A person who may read the run but not message it. */
export const WaitingWithoutPermission: Story = {
  args: args(waitingRun(false)),
  decorators: runStory([waitingRun(false)]),
};

/** The run ended before the reply reached it: the reply is back in the field, for a new run. */
export const EndedWhileReplying: Story = {
  args: args(waitingRun()),
  decorators: runStory([{ ...waitingRun(), refusesReplies: true }]),
  play: async ({ canvasElement }) => {
    const field = await within(canvasElement).findByRole('textbox', { name: /^Message/ });
    await userEvent.type(field, 'Keep the old name, and add a note to the changelog.{Enter}');
  },
};

/** Stopped by an error: the result says which and what to do, and the header runs it again. */
export const Failed: Story = { args: args(failedRun()), decorators: runStory([failedRun()]) };

/** The install deletes the messages and events of old runs: the page says so, and keeps the rest. */
export const RecordDeleted: Story = {
  args: args(doneRun()),
  decorators: runStory([recordDeleted(doneRun())]),
};

/** The same under Activity: no filters over nothing, and no "Nothing has happened yet". */
export const RecordDeletedActivity: Story = {
  ...RecordDeleted,
  parameters: place({ tab: 'activity' }),
};

/** Why it failed is kept, and so is its first message: it can be run again. */
export const RecordDeletedFailed: Story = {
  args: args(failedRun()),
  decorators: runStory([recordDeleted(failedRun())]),
};

/** The failed run's new run, started by a person: a line above its activity names the first. */
export const RunAgain: Story = { args: args(rerunRun()), decorators: runStory([rerunRun()]) };

/** Running it again was refused: the header says why. */
export const RunAgainRefused: Story = {
  args: args(failedRun()),
  decorators: runStory([failedRun()]),
  play: async ({ canvasElement }) => {
    const button = await within(canvasElement).findByRole('button', { name: 'Run again' });
    await userEvent.click(button);
  },
};

/** Before the run is read: its shape, and no text that looks like data. */
export const Loading: Story = { args: args(runningRun()), decorators: unreadRunStory('never') };

export const NotFound: Story = {
  args: args(runningRun()),
  decorators: unreadRunStory(() => new Response('{}', { status: 404 })),
};

export const LoadFailed: Story = {
  args: args(runningRun()),
  decorators: unreadRunStory(() => new Response('{}', { status: 502 })),
};

/** Finished: the composer is gone, and the page opens on the result. */
export const Done: Story = { args: args(doneRun()), decorators: runStory([doneRun()]) };

/** A run started by a platform event, read from its prompt and data block. */
export const EventStarted: Story = {
  args: args(eventStartedRun()),
  decorators: runStory([eventStartedRun()], []),
};

/** Stopped because the agent's monthly budget ran out: says whose budget, and when it resets. */
export const BudgetExhausted: Story = {
  args: args(budgetRun(BUDGETS.monthly)),
  decorators: runStory([budgetRun(BUDGETS.monthly)]),
};

/** Stopped by the run's own ceiling, which has no owner to name and does not reset. */
export const BudgetExhaustedPerRun: Story = {
  args: args(budgetRun(BUDGETS.perRun)),
  decorators: runStory([budgetRun(BUDGETS.perRun)]),
};

/** Stopped by the tenant's budget, which has no name to give: named by its level. */
export const BudgetExhaustedTenant: Story = {
  args: args(budgetRun(BUDGETS.tenant)),
  decorators: runStory([budgetRun(BUDGETS.tenant)]),
};

/** Stopped by a budget the run did not record: a generic stop line. */
export const BudgetExhaustedUnrecorded: Story = {
  args: args(budgetRun()),
  decorators: runStory([budgetRun()]),
};

/**
 * In a chain: the run shares CON-355 in Plane with three earlier runs. The left pane lists the
 * chain in the order it started, and the rail names the run the issue was linked from.
 */
export const InAChain: Story = {
  args: args(chainedRun('short')),
  decorators: runStory([chainedRun('short')]),
};

/** The chain went on after this run, which stands in its place on the timeline. */
export const LongChain: Story = {
  args: args(chainedRun('long')),
  decorators: runStory([chainedRun('long')]),
};

/** The chain holds runs the viewer may not read: the total says that it leaves them out. */
export const ChainWithHiddenRuns: Story = {
  args: args(chainedRun('short', runningRun(), true)),
  decorators: runStory([chainedRun('short', runningRun(), true)]),
};

/** Four agents went on with a run that is still open: the result names them under its last words. */
export const HandedOn: Story = {
  args: args(chainedRun('long', waitingRun())),
  decorators: runStory([chainedRun('long', waitingRun())]),
};

/** The chain's read failed: the run's own sessions still show, with the error beneath them. */
export const ChainError: Story = {
  args: args(chainedRun({ failed: 500 })),
  decorators: runStory([chainedRun({ failed: 500 })]),
};

/** What the sandbox got of its environment's setup script, on the timeline. */
export const SetupScript: Story = { args: args(setupRun()), decorators: runStory([setupRun()]) };
