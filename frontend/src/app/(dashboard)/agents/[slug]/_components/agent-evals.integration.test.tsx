import { useState } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { renderWithProviders, server } from '@keelgate/test-utils';
import type { EvalsResponse, EvalTrial } from '@keelgate/shared/api';
import { AgentEvalsTab, type EvalsView } from './agent-evals';
import { VERSIONS, versionsOf } from './agent-versions-mock-data';
import {
  NEXT,
  NO_DIFFERENCE,
  NOW,
  RUNNING,
  UNSURE,
  evalCase,
  evalsOf,
  trial,
} from './evals-mock-data';

const HAIKU = 'anthropic/claude-haiku-4-5';
const onApplied = vi.fn();
let sent: { method: string; path: string; body: unknown }[] = [];

/** Records a write and answers it. */
const on = (method: 'post' | 'put' | 'patch' | 'delete', path: string, answer: () => Response) =>
  server.use(
    http[method](path, async ({ request }) => {
      const text = await request.text();
      sent.push({
        method: request.method,
        path: new URL(request.url).pathname,
        body: text ? JSON.parse(text) : undefined,
      });
      return answer();
    }),
  );

function serve(evals: EvalsResponse | (() => EvalsResponse), trials: EvalTrial[] = [trial()]) {
  server.use(
    http.get('/api/agents/types/at-1/evals', () =>
      HttpResponse.json(typeof evals === 'function' ? evals() : evals),
    ),
    http.get('/api/agents/eval-trials/:id', ({ params }) =>
      HttpResponse.json(trials.find((t) => t.id === params.id) ?? null),
    ),
    http.get('/api/agents/types/at-1/configurations', () =>
      HttpResponse.json(versionsOf(VERSIONS)),
    ),
    http.get('/api/agents/types/at-1/grader-models', () =>
      HttpResponse.json({
        models: [{ model: 'openai/system-one', display_name: 'System One', kind: 'decision' }],
      }),
    ),
    http.get('/api/models', () =>
      HttpResponse.json({
        data: [NOW.model, HAIKU].map((id) => ({ id, status: 'available', capabilities: ['chat'] })),
      }),
    ),
  );
}

/** The tab with its view held in state, as the agent page holds it in the address. */
function Tab({ start = {} }: { start?: EvalsView }) {
  const [view, setView] = useState<EvalsView>(start);
  return (
    <AgentEvalsTab
      agentTypeId="at-1"
      slug="code-reviewer"
      view={view}
      onView={setView}
      onApplied={onApplied}
    />
  );
}
const render = (start?: EvalsView) => renderWithProviders(<Tab {...(start && { start })} />);

const press = async (name: string | RegExp) =>
  userEvent.click(await screen.findByRole('button', { name }));

beforeEach(() => {
  sent = [];
  onApplied.mockClear();
});

describe('the cases', () => {
  it('says how far each folder is, and prepares a failed one again', async () => {
    serve(evalsOf());
    on('post', '/api/agents/eval-cases/:id/prepare', () =>
      HttpResponse.json(evalCase(), { status: 202 }),
    );
    render();
    expect(await screen.findByText(/Remote branch before-fix not found/)).toBeInTheDocument();
    expect(screen.getByText('Being prepared')).toBeInTheDocument();
    expect(screen.getAllByText('Ready')).toHaveLength(3);
    await press('Prepare again: Reads the tests before it asks for more');
    await waitFor(() =>
      expect(sent).toEqual([
        { method: 'POST', path: '/api/agents/eval-cases/case-4/prepare', body: undefined },
      ]),
    );
  });

  it('adds one with a question', async () => {
    serve(evalsOf({ cases: [], trials: [] }));
    on('post', '/api/agents/types/at-1/evals/cases', () =>
      HttpResponse.json(evalCase(), { status: 201 }),
    );
    render();
    expect(await screen.findByText(/5 to 20 taken from real failures/)).toBeInTheDocument();
    await press('Add case');
    const dialog = within(await screen.findByRole('dialog'));
    await userEvent.type(dialog.getByLabelText('Name'), 'A case');
    await userEvent.type(dialog.getByLabelText('First message'), 'Do it');
    await userEvent.click(dialog.getByRole('button', { name: 'Save case' }));
    expect(await dialog.findByText(/nothing tells a pass from a failure/)).toBeInTheDocument();
    await userEvent.type(dialog.getByLabelText('Check command'), 'test -f done');
    await userEvent.click(dialog.getByRole('button', { name: 'Add question' }));
    await userEvent.type(dialog.getByLabelText('Question 1'), 'Was it careful?');
    await userEvent.selectOptions(dialog.getByLabelText('Right answer'), 'no');
    await userEvent.click(dialog.getByRole('button', { name: 'Save case' }));
    await waitFor(() =>
      expect(sent.map((s) => s.body)).toEqual([
        {
          name: 'A case',
          message: 'Do it',
          prepare_command: '',
          check_command: 'test -f done',
          questions: [{ question: 'Was it careful?', expect: false }],
        },
      ]),
    );
  });

  // An edit of the name or the questions keeps the revision.
  it.each([1, 2])('keeps what was typed when somebody else saved revision %i', async (revision) => {
    let refused = false;
    const seen = evalCase();
    const theirs = { ...seen, revision, name: 'Theirs', updated_at: '2026-12-28T01:02:03.456789Z' };
    serve(() => evalsOf({ cases: [refused ? theirs : seen] }));
    on('put', '/api/agents/eval-cases/case-1', () => {
      if (refused) return HttpResponse.json(evalCase({ revision: 2 }));
      refused = true;
      return HttpResponse.json(
        { code: 'conflict', message: 'not now: the case changed since it was read' },
        { status: 409 },
      );
    });
    render();
    await press(/^Edit: /);
    const dialog = within(await screen.findByRole('dialog'));
    const name = dialog.getByLabelText('Name');
    await userEvent.clear(name);
    await userEvent.type(name, 'Mine');
    await userEvent.click(dialog.getByRole('button', { name: 'Save changes' }));
    expect(await dialog.findByText(/Somebody else changed this case/)).toBeInTheDocument();
    expect(name).toHaveValue('Mine');
    await userEvent.click(dialog.getByRole('button', { name: 'Save changes' }));
    await waitFor(() => expect(sent).toHaveLength(2));
    expect(sent.map((s) => s.body)).toMatchObject([
      { revision: 1, updated_at: seen.updated_at },
      { revision, updated_at: theirs.updated_at },
    ]);
  });

  it('says that a comparison is in the way, which is a 409 too', async () => {
    serve(evalsOf({ cases: [evalCase()] }));
    on('put', '/api/agents/eval-cases/case-1', () =>
      HttpResponse.json(
        { code: 'conflict', message: 'not now: a comparison runs' },
        { status: 409 },
      ),
    );
    render();
    await press(/^Edit: /);
    const dialog = within(await screen.findByRole('dialog'));
    await userEvent.type(dialog.getByLabelText('Name'), '!');
    await userEvent.click(dialog.getByRole('button', { name: 'Save changes' }));
    expect(await dialog.findByText('A comparison runs')).toBeInTheDocument();
  });

  it('removes one after a question', async () => {
    serve(evalsOf({ cases: [evalCase()] }));
    on('delete', '/api/agents/eval-cases/case-1', () => new HttpResponse(null, { status: 204 }));
    render();
    await press(/^Remove: /);
    expect(sent).toEqual([]);
    await press('Remove case');
    await waitFor(() => expect(sent).toHaveLength(1));
  });

  it('hides every action from a reader', async () => {
    serve(evalsOf({ can_write: false }));
    render();
    expect(await screen.findByText(/You can read the evals/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /^(Add|Edit|Prepare|Remove|Compare)/ })).toBeNull();
    expect(screen.getByRole('radio', { name: 'Hold' })).toBeDisabled();
  });

  it('explains an agent that cannot be tried', async () => {
    serve(evalsOf({ cases: [], trials: [], can_try: false }));
    render();
    expect(await screen.findByText('This agent cannot be tried')).toBeInTheDocument();
    expect(screen.getByText(/access of the person who starts it/)).toBeInTheDocument();
  });
});

describe('a new comparison', () => {
  it('says how many runs it may take and sends only what differs', async () => {
    serve(evalsOf());
    on('post', '/api/agents/types/at-1/evals/trials', () =>
      HttpResponse.json(trial(), { status: 201 }),
    );
    render();
    await press('Compare');
    const dialog = within(await screen.findByRole('dialog'));
    expect(
      dialog.getByText('3 cases are ready, so it takes at least 3 and at most 36 runs.'),
    ).toBeInTheDocument();
    expect(
      dialog.getByText(/Both versions work with the memories that the agent has in use now/),
    ).toBeInTheDocument();
    expect(dialog.getByLabelText('Instructions')).toHaveValue(NOW.instructions);
    await userEvent.click(dialog.getByRole('button', { name: 'Compare' }));
    expect(await dialog.findByText(/Change something first/)).toBeInTheDocument();
    await dialog.findByRole('option', { name: HAIKU });
    await userEvent.selectOptions(dialog.getByLabelText('Model'), HAIKU);
    await dialog.findByRole('option', { name: 'System One' });
    await userEvent.selectOptions(
      dialog.getByLabelText('Model for the questions'),
      'openai/system-one',
    );
    await userEvent.click(dialog.getByRole('button', { name: 'Compare' }));
    await waitFor(() =>
      expect(sent.map((s) => s.body)).toEqual([
        { model: HAIKU, grader_model: 'openai/system-one', limit_usd: 20 },
      ]),
    );
    // It opens the comparison that began.
    expect(await screen.findByRole('heading', { name: 'Comparison' })).toBeInTheDocument();
  });

  it('starts from an earlier version that the address names', async () => {
    serve(evalsOf());
    on('post', '/api/agents/types/at-1/evals/trials', () =>
      HttpResponse.json(trial(), { status: 201 }),
    );
    render({ compare: 'd4' });
    const dialog = within(await screen.findByRole('dialog'));
    await waitFor(() => expect(dialog.getByLabelText('Version')).toHaveValue('d4'));
    await userEvent.clear(dialog.getByLabelText('Limit in USD'));
    await userEvent.type(dialog.getByLabelText('Limit in USD'), '5');
    await userEvent.click(dialog.getByRole('button', { name: 'Compare' }));
    await waitFor(() => expect(sent.map((s) => s.body)).toEqual([{ digest: 'd4', limit_usd: 5 }]));
  });
});

describe('a comparison that the limit of the factory keeps from its start', () => {
  it('says why, and keeps the form', async () => {
    serve(evalsOf());
    on('post', '/api/agents/types/at-1/evals/trials', () =>
      HttpResponse.json(
        {
          message: 'the runs of this factory have reached its limit of $50.00 for this month',
          details: { reason: 'factory_limit' },
        },
        { status: 409 },
      ),
    );
    render({ compare: 'd4' });
    const dialog = within(await screen.findByRole('dialog'));
    await waitFor(() => expect(dialog.getByLabelText('Version')).toHaveValue('d4'));
    await userEvent.click(dialog.getByRole('button', { name: 'Compare' }));
    expect(
      await dialog.findByText(
        'The runs of this factory have reached its limit of $50.00 for this month',
      ),
    ).toBeInTheDocument();
  });
});

describe('one comparison', () => {
  it('shows both versions by case, and the runs of one with output and answers', async () => {
    serve(evalsOf());
    render({ trial: 'trial-1' });
    expect(
      await screen.findByText(
        'The new version broke “Finds the caller that still divides by 1000”.',
      ),
    ).toBeInTheDocument();
    expect(screen.getByText('2 of 2 passed, 3 results reused')).toBeInTheDocument();
    expect(screen.getByText('0 of 4 passed')).toBeInTheDocument();
    expect(screen.getByText('$1.89 of $20.00')).toBeInTheDocument();
    expect(
      screen.getByText('2 in use when it began, the same for both versions'),
    ).toBeInTheDocument();
    await press(/^Show the runs of Finds the caller/);
    expect(screen.getAllByText(/The change looks right/).length).toBeGreaterThan(0);
    expect(screen.getAllByText(/names no caller of Distance/).length).toBeGreaterThan(0);
    expect(screen.getAllByRole('link', { name: 'Open run' })).toHaveLength(6);
  });

  it('asks for a reason before it uses a worse version, and sends the changed fields only', async () => {
    serve(evalsOf());
    on('patch', '/api/agents/types/at-1', () => HttpResponse.json({ data: {} }));
    render({ trial: 'trial-1' });
    await press('Use the new version');
    const dialog = within(await screen.findByRole('dialog'));
    const use = dialog.getByRole('button', { name: 'Use it all the same' });
    expect(use).toBeDisabled();
    await userEvent.type(dialog.getByLabelText('Reason to save it all the same'), 'Cheaper');
    await userEvent.click(use);
    await waitFor(() =>
      expect(sent.map((s) => s.body)).toEqual([
        { system_prompt: NEXT.instructions, model_id: NEXT.model, untried_reason: 'Cheaper' },
      ]),
    );
    expect(onApplied).toHaveBeenCalledTimes(1);
  });

  it('uses one without a broken case at once, and asks when the gate holds it back', async () => {
    serve(evalsOf(), [NO_DIFFERENCE]);
    on('patch', '/api/agents/types/at-1', () =>
      HttpResponse.json(
        { code: 'untried_version', message: 'held', details: { verdict: 'unsure' } },
        { status: 409 },
      ),
    );
    render({ trial: 'trial-2' });
    await press('Use the new version');
    const dialog = within(await screen.findByRole('dialog'));
    await userEvent.click(dialog.getByRole('button', { name: 'Use the new version' }));
    expect(await dialog.findByText(/could not tell/)).toBeInTheDocument();
    expect(sent[0]?.body).not.toHaveProperty('untried_reason');
  });

  it('stops an open one after a question', async () => {
    serve(evalsOf({ trials: [RUNNING] }), [RUNNING]);
    on('post', '/api/agents/eval-trials/trial-4/stop', () => HttpResponse.json(RUNNING));
    render({ trial: 'trial-4' });
    await press('Stop');
    expect(sent).toEqual([]);
    await press('Stop comparison');
    await waitFor(() => expect(sent).toHaveLength(1));
    expect(screen.queryByRole('button', { name: 'Use the new version' })).toBeNull();
  });

  it('reads an open one again until it is done', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    let reads = 0;
    serve(evalsOf());
    server.use(
      http.get('/api/agents/eval-trials/trial-4', () => {
        reads += 1;
        return HttpResponse.json(reads < 2 ? RUNNING : { ...UNSURE, id: 'trial-4' });
      }),
    );
    render({ trial: 'trial-4' });
    expect(await screen.findByText('Running', { selector: '[data-variant], *' })).toBeTruthy();
    await vi.advanceTimersByTimeAsync(5_100);
    expect(await screen.findByText(/as well\. There is no result for/)).toBeInTheDocument();
    await vi.advanceTimersByTimeAsync(20_000);
    expect(reads).toBe(2);
    vi.useRealTimers();
  });

  it('offers no use of a version to an agent of a repository', async () => {
    serve(evalsOf({ can_apply: false }));
    render({ trial: 'trial-1' });
    expect(await screen.findByText(/changed in its file or repository/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Use the new version' })).toBeNull();
  });
});

describe('the gate', () => {
  it('sets it and says what each does', async () => {
    serve(evalsOf());
    on('put', '/api/agents/types/at-1/evals/gate', () => new HttpResponse(null, { status: 204 }));
    render();
    await userEvent.click(await screen.findByRole('radio', { name: 'Hold' }));
    await waitFor(() => expect(sent.map((s) => s.body)).toEqual([{ gate: 'hold' }]));
    expect(screen.getByText(/when a person gives a reason/)).toBeInTheDocument();
  });

  it.each([
    [{ gate: 'warn', verdict: '' }, /No comparison tried the present version/],
    [{ gate: 'warn', verdict: 'worse' }, /found worse/],
    [{ gate: 'warn', verdict: 'no_difference' }, null],
    [{ gate: 'off', verdict: '' }, null],
  ] as const)('for %j shows %s', async (over, words) => {
    serve(evalsOf(over));
    render();
    await screen.findByRole('radio', { name: 'Hold' });
    if (words) expect(screen.getByText(words)).toBeInTheDocument();
    else expect(screen.queryByText(/present version was found|No comparison tried/)).toBeNull();
  });
});
