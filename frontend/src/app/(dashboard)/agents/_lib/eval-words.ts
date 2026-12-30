/** What the console says about a comparison of two versions, and the counts behind it. */

import { plural } from '@keelgate/utils';
import type {
  AgentVersion,
  CaseVerdict,
  EvalCase,
  EvalGate,
  EvalResult,
  EvalTrial,
  TrialVerdict,
} from '@keelgate/shared/api';

type Tone = 'healthy' | 'error' | 'degraded' | 'muted' | 'pending';

export const CASE_VERDICT: Record<CaseVerdict, { label: string; why?: string; tone: Tone }> = {
  same: { label: 'Same', tone: 'healthy' },
  worse: { label: 'Worse', why: 'The new version broke it.', tone: 'error' },
  unsure: { label: 'Not sure', why: 'The present version failed as well.', tone: 'degraded' },
  unstable: {
    label: 'Unstable',
    why: 'The present version does not pass it three times of three.',
    tone: 'muted',
  },
  broken: { label: 'No result', why: 'Its runs kept ending without one.', tone: 'muted' },
};

export const FOLDER_WORDS: Record<EvalCase['folder'], { label: string; tone: Tone }> = {
  waiting: { label: 'Waits to be prepared', tone: 'muted' },
  running: { label: 'Being prepared', tone: 'pending' },
  ready: { label: 'Ready', tone: 'healthy' },
  failed: { label: 'Not prepared', tone: 'error' },
};

/** The runs one case may take: both versions, three tries each, and again when the new one fails. */
export const RUNS_OF_A_CASE = { least: 1, most: 12 };

export const GATES: { value: EvalGate; label: string; sentence: string }[] = [
  { value: 'off', label: 'Off', sentence: 'A new version is saved as it is.' },
  {
    value: 'warn',
    label: 'Warn',
    sentence: 'A new version is saved, and a notice says when no comparison tried it.',
  },
  {
    value: 'hold',
    label: 'Hold',
    sentence:
      'A new version is saved once a comparison found no broken case and at least half of its cases counted, or when a person gives a reason.',
  },
];

export const isOpen = (trial: EvalTrial): boolean =>
  trial.state === 'queued' || trial.state === 'running';

/** "A", "A and B", "A, B and C", each in quotes since a name may hold a comma. */
export function namesOf(names: string[]): string {
  const quoted = names.map((name) => `“${name}”`);
  return quoted.length > 1
    ? `${quoted.slice(0, -1).join(', ')} and ${quoted.at(-1)}`
    : quoted.join('');
}

const casesWith = (trial: EvalTrial, verdict: CaseVerdict): string[] =>
  trial.cases.filter((c) => trial.case_verdicts?.[c.id] === verdict).map((c) => c.name);

/** Why a comparison that is done could not tell. */
function unsureBecause(trial: EvalTrial): string {
  const failed = casesWith(trial, 'unsure');
  const broken = casesWith(trial, 'broken');
  const reasons = [
    failed.length > 0 && `The present version failed ${namesOf(failed)} as well.`,
    broken.length > 0 && `There is no result for ${namesOf(broken)}.`,
  ].filter((reason) => typeof reason === 'string');
  if (reasons.length) return reasons.join(' ');
  const counted = casesWith(trial, 'same').length;
  return counted > 0
    ? `Only ${counted} of ${trial.cases.length} cases counted. The present version does not pass the others three times of three.`
    : 'No case counts: the present version passes none of them three times of three.';
}

/** The verdict of a comparison, or how far it is, as a word and a sentence. */
export function trialWords(trial: EvalTrial): { label: string; sentence: string; tone: Tone } {
  switch (trial.state) {
    case 'queued':
      return {
        label: 'Waiting',
        sentence: 'It begins when no other run waits.',
        tone: 'muted',
      };
    case 'running':
      return {
        label: 'Running',
        sentence: 'Its runs go one at a time, and only while no other run waits.',
        tone: 'pending',
      };
    case 'stopped':
      return {
        label: 'Stopped',
        sentence: `${trial.stop_reason ?? 'It ended early.'} It says nothing about the new version.`,
        tone: 'muted',
      };
  }
  switch (trial.verdict) {
    case 'worse':
      return {
        label: 'Worse',
        sentence: `The new version broke ${namesOf(casesWith(trial, 'worse'))}.`,
        tone: 'error',
      };
    case 'no_difference':
      return {
        label: 'No difference',
        sentence: `${casesWith(trial, 'same').length} of ${plural(trial.cases.length, 'case', 'cases')} counted, and none is broken. Small losses do not show in a set this size.`,
        tone: 'healthy',
      };
    default:
      return { label: 'Not sure', sentence: unsureBecause(trial), tone: 'degraded' };
  }
}

export interface SideCount {
  passed: number;
  tried: number;
  /** Results that earlier comparisons left. Whether they passed is not said. */
  reused: number;
}

/** The runs of one case in the order they began, and what each version got. */
export function caseRuns(trial: EvalTrial, caseId: string) {
  const runs = (trial.results ?? [])
    .filter((r) => r.case_id === caseId)
    .sort((a, b) => Date.parse(a.started_at) - Date.parse(b.started_at));
  const count = (side: EvalResult['side'], reused = 0): SideCount => {
    const done = runs.filter((r) => r.side === side && r.state === 'done');
    return { passed: done.filter((r) => r.passed).length, tried: done.length, reused };
  };
  return { runs, before: count('before', trial.reused?.[caseId]), after: count('after') };
}

/** "2 of 3 passed", with what earlier comparisons left. `open` is whether more runs may come. */
export function countWords({ passed, tried, reused }: SideCount, open = false): string {
  const own = tried > 0 ? `${passed} of ${tried} passed` : '';
  const before = reused > 0 ? `${reused} ${reused === 1 ? 'result' : 'results'} reused` : '';
  return [own, before].filter(Boolean).join(', ') || (open ? 'Not run yet' : 'Not run');
}

const FIELDS = {
  instructions: 'system_prompt',
  model: 'model_id',
  reasoning_effort: 'reasoning_effort',
  framework: 'framework',
} as const satisfies Record<keyof AgentVersion, string>;

/** The fields of an edit that make an agent which works like `now` work like `after`. */
export function editOf(now: AgentVersion, after: AgentVersion): Record<string, string> {
  return Object.fromEntries(
    (Object.keys(FIELDS) as (keyof AgentVersion)[])
      .filter((key) => now[key] !== after[key])
      .map((key) => [FIELDS[key], after[key]]),
  );
}

export const sameVersion = (a: AgentVersion, b: AgentVersion): boolean =>
  Object.keys(editOf(a, b)).length === 0;

/** Whether saving the version of a comparison needs a reason: always when it is worse. */
export const needsReason = (verdict: TrialVerdict, gate: EvalGate): boolean =>
  verdict === 'worse' || (gate === 'hold' && verdict !== 'no_difference');
