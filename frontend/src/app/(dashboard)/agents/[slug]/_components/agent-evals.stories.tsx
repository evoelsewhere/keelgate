import type { Meta, StoryObj } from '@storybook/react';
import { expect, userEvent, waitFor, within } from 'storybook/test';
import type { EvalsResponse, EvalTrial } from '@keelgate/shared/api';
import type { MockRequest, MockRoutes } from '@keelgate/storybook/mock-api';
import { CODE_REVIEWER } from '../../_components/agents-mock-data';
import { rowFor, runRowsFor, runsFor, withRoutes } from './agent-detail-page-mock-data';
import { graderFleet } from './agent-grades-mock-data';
import { mockOverview } from './agent-overview-mock-data';
import { VERSIONS, versionsOf } from './agent-versions-mock-data';
import {
  CASES,
  NO_DIFFERENCE,
  RUNNING,
  STOPPED,
  TOO_FEW,
  UNSURE,
  evalsOf,
  trial,
} from './evals-mock-data';
import { AgentDetailShell } from './agent-detail-shell';

/** The agent page's Evals tab: cases from real work, and comparisons of two versions on them. */
const meta: Meta<typeof AgentDetailShell> = {
  title: 'Pages/Agents/Detail/Evals',
  component: AgentDetailShell,
  parameters: { layout: 'fullscreen' },
  args: {
    initialAgent: rowFor(CODE_REVIEWER),
    initialRuns: runRowsFor(CODE_REVIEWER),
    initialNextCursor: null,
    initialError: null,
    initialStatus: 'success',
    initialOverview: mockOverview(CODE_REVIEWER.slug, '7d'),
  },
};

export default meta;
type Story = StoryObj<typeof AgentDetailShell>;

const TRIALS = [trial(), NO_DIFFERENCE, UNSURE, TOO_FEW, RUNNING, STOPPED];

const routes = (evals: EvalsResponse, more: MockRoutes = {}): MockRoutes => ({
  'GET /api/agents/types/:id/evals': evals,
  'GET /api/agents/types/:id/configurations': versionsOf(VERSIONS),
  'GET /api/agents/types/:id/grader-models': {
    models: [{ model: 'openai/system-one', display_name: 'System One', kind: 'decision' }],
  },
  'GET /api/agents/eval-trials/:id': ({ url }: MockRequest) =>
    TRIALS.find((t) => url.pathname.endsWith(`/${t.id}`)),
  ...more,
});

const at = (query: Record<string, string>) => ({
  nextjs: { appDirectory: true, navigation: { pathname: '/agents/code-reviewer', query } },
});

const story = (evals: EvalsResponse, query: Record<string, string> = {}, more?: MockRoutes) => ({
  decorators: withRoutes(
    CODE_REVIEWER,
    mockOverview,
    runsFor(CODE_REVIEWER),
    graderFleet(),
    routes(evals, more),
  ),
  parameters: at({ tab: 'evals', ...query }),
});

const press =
  (name: string | RegExp): NonNullable<Story['play']> =>
  async ({ canvasElement }) => {
    const body = within(canvasElement.ownerDocument.body);
    const [button] = await body.findAllByRole('button', { name });
    await userEvent.click(button!);
  };

/** Cases in each state of their folder, the latest comparisons and the gate. */
export const Default: Story = story(evalsOf());

export const Empty: Story = story(evalsOf({ cases: [], trials: [] }));

/** The gate warns, and no comparison tried the present version. */
export const WarnsUntried: Story = story(evalsOf({ gate: 'warn' }));

/** An agent that works with a person's access. */
export const CannotBeTried: Story = story(evalsOf({ cases: [], trials: [], can_try: false }));

export const ReadOnly: Story = story(evalsOf({ can_write: false }));

export const Loading: Story = story(
  evalsOf(),
  {},
  { 'GET /api/agents/types/:id/evals': () => new Promise(() => undefined) },
);

export const NotLoaded: Story = story(
  evalsOf(),
  {},
  {
    'GET /api/agents/types/:id/evals': () =>
      Response.json({ message: 'the evals are not available right now' }, { status: 500 }),
  },
);

/** The form of a case, with one sentence on what each command does. */
export const CaseForm: Story = { ...Default, play: press(/^Edit: Finds the caller/) };

/** What to compare, how many runs it may take, and what it may cost. */
export const CompareForm: Story = { ...Default, play: press('Compare') };

/** The form from the Versions tab, with the version chosen. */
export const CompareEarlier: Story = story(evalsOf(), { compare: 'd4' });

const open = (t: EvalTrial, evals = evalsOf()) => story(evals, { trial: t.id });

/** The new version broke a case. */
export const Worse: Story = open(trial());

/** The same with the runs of the broken case opened. */
export const WorseRuns: Story = { ...Worse, play: press(/^Show the runs of Finds the caller/) };

/** Using a worse version all the same needs a reason. */
export const WorseApply: Story = { ...Worse, play: press('Use the new version') };

export const NoDifference: Story = open(NO_DIFFERENCE);
export const Unsure: Story = open(UNSURE);

/** Too few cases count to say that nothing broke. */
export const TooFewCount: Story = open(TOO_FEW, evalsOf({ gate: 'hold' }));

/** The same in the list, beside one where most counted. */
export const TooFewInTheList: Story = story(
  evalsOf({ gate: 'hold', trials: [TOO_FEW, NO_DIFFERENCE] }),
);

export const Running: Story = open(RUNNING, evalsOf({ trials: [RUNNING] }));
export const Stopped: Story = open(STOPPED);

/** The Versions tab with the notice of a gate that warns, and the way to a comparison. */
export const VersionsNotice: Story = {
  ...story(evalsOf({ gate: 'warn', cases: CASES })),
  parameters: at({ tab: 'versions' }),
};

/** The Configure modal after the gate held the version back. */
export const ConfigureHeld: Story = {
  ...story(
    evalsOf({ gate: 'hold' }),
    {},
    {
      'PATCH /api/agents/types/:id': () =>
        Response.json(
          {
            code: 'untried_version',
            message: 'this agent takes no new version before a comparison tried it',
            details: { verdict: '' },
          },
          { status: 409 },
        ),
    },
  ),
  play: async (ctx) => {
    await press('Configure')(ctx);
    const dialog = within(await within(ctx.canvasElement.ownerDocument.body).findByRole('dialog'));
    const select = () =>
      dialog.queryByRole<HTMLSelectElement>('combobox', { name: 'Configuration sections' });
    const entry = () => dialog.queryByRole('button', { name: /Behaviour/ });
    // A phone has a select where a wider page has the list.
    await waitFor(() => expect(select() ?? entry()).not.toBeNull());
    const list = select();
    if (list)
      await userEvent.selectOptions(list, within(list).getByRole('option', { name: /Behaviour/ }));
    else await userEvent.click(entry()!);
    await userEvent.type(dialog.getByLabelText(/System instructions/), ' Be brief.');
    await userEvent.click(dialog.getByRole('button', { name: 'Save changes' }));
  },
};
