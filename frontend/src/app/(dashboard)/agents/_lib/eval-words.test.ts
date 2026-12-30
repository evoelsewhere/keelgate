import { describe, expect, it } from 'vitest';
import {
  NEXT,
  NO_DIFFERENCE,
  NOW,
  RUNNING,
  STOPPED,
  TOO_FEW,
  UNSURE,
  trial,
} from '../[slug]/_components/evals-mock-data';
import { caseProblems } from './eval-form';
import { caseRuns, countWords, editOf, needsReason, sameVersion, trialWords } from './eval-words';

describe('trialWords', () => {
  it('names the cases that broke', () => {
    expect(trialWords(trial()).sentence).toBe(
      'The new version broke “Finds the caller that still divides by 1000”.',
    );
  });

  it('does not call no difference as good, and says how many cases it rests on', () => {
    expect(trialWords(NO_DIFFERENCE).sentence).toBe(
      '2 of 3 cases counted, and none is broken. Small losses do not show in a set this size.',
    );
  });

  it('says why it is not sure', () => {
    expect(trialWords(UNSURE).sentence).toBe(
      'The present version failed “Finds the caller that still divides by 1000” as well. There is no result for “Leaves a harmless rename alone”.',
    );
    const none = trial({ verdict: 'unsure', case_verdicts: { 'case-1': 'unstable' } });
    expect(trialWords(none).sentence).toMatch(/^No case counts/);
    expect(trialWords(TOO_FEW).sentence).toBe(
      'Only 1 of 5 cases counted. The present version does not pass the others three times of three.',
    );
  });

  it('says how far an open one is and why one stopped', () => {
    expect(trialWords(RUNNING).label).toBe('Running');
    expect(trialWords(STOPPED).sentence).toBe(
      'It reached its limit of 2.00 USD. It says nothing about the new version.',
    );
    const stop_reason =
      'Not started: the runs of this factory have reached its limit of $50.00 for this month.';
    expect(trialWords({ ...STOPPED, stop_reason }).sentence).toBe(
      `${stop_reason} It says nothing about the new version.`,
    );
  });
});

describe('caseRuns', () => {
  it('counts each version and what was reused', () => {
    const { before, after, runs } = caseRuns(trial(), 'case-1');
    expect(runs).toHaveLength(6);
    expect(countWords(before)).toBe('2 of 2 passed, 3 results reused');
    expect(countWords(after)).toBe('0 of 4 passed');
    expect(countWords(caseRuns(trial(), 'case-2').before)).toBe('3 results reused');
  });

  it('leaves a run without a result out of the count', () => {
    expect(countWords(caseRuns(UNSURE, 'case-2').after)).toBe('Not run');
    expect(countWords(caseRuns(RUNNING, 'case-2').after, true)).toBe('Not run yet');
  });
});

describe('editOf', () => {
  it('holds the changed fields only', () => {
    expect(editOf(NOW, NEXT)).toEqual({ system_prompt: NEXT.instructions, model_id: NEXT.model });
    expect(editOf(NOW, { ...NOW, reasoning_effort: 'low', framework: 'codex' })).toEqual({
      reasoning_effort: 'low',
      framework: 'codex',
    });
    expect(sameVersion(NOW, { ...NOW })).toBe(true);
  });
});

it.each([
  ['worse', 'off', true],
  ['unsure', 'off', false],
  ['unsure', 'hold', true],
  ['no_difference', 'hold', false],
] as const)('a version that is %s under the gate %s needs a reason: %s', (verdict, gate, needs) => {
  expect(needsReason(verdict, gate)).toBe(needs);
});

it('caseProblems names each field', () => {
  const body = {
    name: 'A',
    message: 'M',
    prepare_command: '',
    check_command: 'true',
    questions: [],
  };
  expect(caseProblems(body)).toEqual({});
  expect(Object.keys(caseProblems({ ...body, name: '', message: ' ', check_command: '' }))).toEqual(
    ['name', 'message', 'check_command'],
  );
  expect(caseProblems({ ...body, message: 'é'.repeat(16_385) }).message).toMatch(/32 KB/);
  expect(caseProblems({ ...body, questions: [{ question: ' ', expect: true }] }).questions).toBe(
    'Write the question or remove it.',
  );
});
