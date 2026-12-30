/** Mock evals of the Code Reviewer, as the BFF answers. */
import type {
  AgentVersion,
  EvalCase,
  EvalResult,
  EvalsResponse,
  EvalTrial,
} from '@keelgate/shared/api';
import { CODE_REVIEWER, DAY, ago } from '../../_components/agents-mock-data';
import { INSTRUCTIONS_CHANGE } from './agent-versions-mock-data';

export const NOW: AgentVersion = {
  instructions: CODE_REVIEWER.system_prompt,
  model: 'anthropic/claude-sonnet-4-6',
  reasoning_effort: '',
  framework: 'claude-code',
};

const HAIKU = 'anthropic/claude-haiku-4-5';
/** What the comparisons below tried. */
export const NEXT: AgentVersion = {
  ...NOW,
  instructions: INSTRUCTIONS_CHANGE.before!,
  model: HAIKU,
};

export function evalCase(over: Partial<EvalCase> = {}): EvalCase {
  return {
    id: 'case-1',
    agent_type_id: CODE_REVIEWER.id,
    name: 'Finds the caller that still divides by 1000',
    message:
      'Review this change and write your review to review.md.\n\nTitle: Distance: return metres instead of kilometres\n\nThe change is in change.diff.',
    prepare_command:
      'gh repo clone example-org/geo-utils . -- --branch before-fix\ngh pr diff 12 --repo example-org/geo-utils > change.diff',
    check_command: 'grep -q "route.go" review.md && grep -qi "1000" review.md',
    questions: [{ question: 'Does the review name Route.Length?', expect: true }],
    from_run_id: '3f2c9a10-5b7e-4d21-9c8a-6e1f0b7d2a44',
    revision: 1,
    folder: 'ready',
    prepared_at: ago(6 * DAY),
    created_by: 'usr_42b7e9',
    created_at: ago(6 * DAY),
    updated_at: ago(6 * DAY),
    ...over,
  };
}

export const CASES: EvalCase[] = [
  evalCase(),
  evalCase({
    id: 'case-2',
    name: 'Leaves a harmless rename alone',
    check_command: 'test "$(cat review.md | wc -l)" -lt 5',
    questions: [],
    from_run_id: undefined,
  }),
  evalCase({
    id: 'case-3',
    name: 'Flags a migration without a down step',
    check_command: 'grep -qi "down" review.md',
    questions: [],
  }),
  evalCase({
    id: 'case-4',
    name: 'Reads the tests before it asks for more',
    folder: 'failed',
    prepared_at: undefined,
    folder_run_id: '9b1d0e6f-3a8c-4d21-8f7a-5b7e6e1f0b7d',
    folder_error: 'fatal: Remote branch before-fix not found in upstream origin\nExit code 128.',
    questions: [],
  }),
  evalCase({
    id: 'case-5',
    name: 'Answers a question in a comment',
    folder: 'running',
    prepared_at: undefined,
    folder_run_id: '7c1d0e6f-3a8c-4d21-8f7a-5b7e6e1f0b7d',
    questions: [],
  }),
];

let n = 0;
function result(over: Partial<EvalResult>): EvalResult {
  n += 1;
  return {
    id: `result-${n}`,
    case_id: 'case-1',
    side: 'before',
    round: 'base',
    run_id: `5b7e${String(n).padStart(4, '0')}-5b7e-4d21-9c8a-6e1f0b7d2a44`,
    state: 'done',
    passed: true,
    output: '',
    answers: [],
    cost_usd: 0.21,
    started_at: ago(DAY - n * 300_000),
    ended_at: ago(DAY - n * 300_000 - 200_000),
    ...over,
  };
}

const NAMED = 'Does the review name Route.Length?';
const missed = (round: EvalResult['round']) =>
  result({
    side: 'after',
    round,
    passed: false,
    output: 'review.md:1: The change looks right.\nExit code 1.',
    answers: [
      { question: NAMED, verdict: 'fail', reason: 'The review names no caller of Distance.' },
    ],
  });
const named = (round: EvalResult['round']) =>
  result({
    round,
    output: 'review.md:4: geo/route.go still divides by 1000.',
    answers: [{ question: NAMED, verdict: 'pass', reason: 'It names Route.Length in line 4.' }],
  });

export const RESULTS: EvalResult[] = [
  missed('screen'),
  missed('screen'),
  named('confirm'),
  missed('confirm'),
  named('confirm'),
  missed('confirm'),
  result({ case_id: 'case-2', side: 'after', round: 'screen' }),
  result({ case_id: 'case-3' }),
  result({ case_id: 'case-3', passed: false, output: 'Exit code 1.' }),
];

export function trial(over: Partial<EvalTrial> = {}): EvalTrial {
  return {
    id: 'trial-1',
    agent_type_id: CODE_REVIEWER.id,
    before: NOW,
    after: NEXT,
    changes: [
      {
        field: 'instructions',
        before: INSTRUCTIONS_CHANGE.after,
        after: INSTRUCTIONS_CHANGE.before,
      },
      { field: 'model', before: NOW.model, after: HAIKU },
    ],
    cases: CASES.slice(0, 3).map(({ id, name, revision }) => ({ id, name, revision })),
    memories: [
      { id: 'mem-1', version: 1, start: true },
      { id: 'mem-2', version: 3, start: true },
    ],
    grader_model: 'openai/system-one',
    limit_usd: 20,
    state: 'done',
    verdict: 'worse',
    case_verdicts: { 'case-1': 'worse', 'case-2': 'same', 'case-3': 'unstable' },
    created_by: 'usr_42b7e9',
    created_at: ago(DAY),
    ended_at: ago(DAY - 3 * 3_600_000),
    results: RESULTS,
    spent_usd: 1.89,
    runs: RESULTS.length,
    reused: { 'case-1': 3, 'case-2': 3, 'case-3': 0 },
    ...over,
  };
}

export const NO_DIFFERENCE = trial({
  id: 'trial-2',
  verdict: 'no_difference',
  case_verdicts: { 'case-1': 'same', 'case-2': 'same', 'case-3': 'unstable' },
  results: [
    result({ side: 'after', round: 'screen' }),
    result({ case_id: 'case-2', side: 'after', round: 'screen' }),
    result({ case_id: 'case-3', passed: false, output: 'Exit code 1.' }),
  ],
  runs: 3,
  spent_usd: 0.63,
});

/** One case of five counted, so that no broken one says little. */
export const TOO_FEW = trial({
  id: 'trial-6',
  verdict: 'unsure',
  cases: CASES.map(({ id, name, revision }) => ({ id, name, revision })),
  case_verdicts: {
    'case-1': 'same',
    'case-2': 'unstable',
    'case-3': 'unstable',
    'case-4': 'unstable',
    'case-5': 'unstable',
  },
  results: [
    result({ side: 'after', round: 'screen' }),
    ...['case-2', 'case-3', 'case-4', 'case-5'].map((case_id) =>
      result({ case_id, passed: false, output: 'Exit code 1.' }),
    ),
  ],
  reused: { 'case-1': 3 },
  runs: 5,
  spent_usd: 1.05,
});

export const UNSURE = trial({
  id: 'trial-3',
  verdict: 'unsure',
  case_verdicts: { 'case-1': 'unsure', 'case-2': 'broken', 'case-3': 'same' },
  results: [
    ...RESULTS.slice(0, 6).map((r) => ({ ...r, passed: false })),
    result({
      case_id: 'case-2',
      side: 'after',
      round: 'screen',
      state: 'error',
      passed: null,
      output: 'The run is gone.',
    }),
  ],
});

export const RUNNING = trial({
  id: 'trial-4',
  state: 'running',
  verdict: '',
  case_verdicts: {},
  ended_at: undefined,
  results: [
    ...RESULTS.slice(0, 3),
    result({ side: 'after', round: 'confirm', state: 'running', passed: null, cost_usd: 0 }),
  ],
  runs: 4,
  spent_usd: 0.63,
});

export const STOPPED = trial({
  id: 'trial-5',
  state: 'stopped',
  verdict: '',
  case_verdicts: { 'case-2': 'same' },
  stop_reason: 'It reached its limit of 2.00 USD.',
  limit_usd: 2,
  spent_usd: 2.11,
});

/** A trial as a list holds it. */
const listed = (t: EvalTrial): EvalTrial => ({ ...t, results: undefined, reused: undefined });

export function evalsOf(over: Partial<EvalsResponse> = {}): EvalsResponse {
  return {
    cases: CASES,
    trials: [trial(), NO_DIFFERENCE, UNSURE, STOPPED].map(listed),
    gate: 'off',
    now: NOW,
    verdict: '',
    can_write: true,
    can_try: true,
    can_apply: true,
    max_cases: 50,
    ...over,
  };
}
