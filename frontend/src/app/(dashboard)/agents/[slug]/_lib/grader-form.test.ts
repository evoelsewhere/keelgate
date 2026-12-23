import { describe, expect, it } from 'vitest';
import { graderFleet } from '../_components/agent-grades-mock-data';
import {
  bodyOf,
  draftOf,
  makesNewVersion,
  newGrader,
  newQuestion,
  numberProblems,
  passSentence,
  withType,
} from './grader-form';

const detail = () => ({
  ...graderFleet().detail['ci-read']!,
  threshold: { pass: 0.7, fail: 0.3 },
  questions: [
    {
      name: 'kind',
      type: 'choice' as const,
      question: 'What changed?',
      options: [
        { name: 'code', description: 'Code' },
        { name: 'docs', description: 'Docs' },
        { name: 'none', description: 'None of the other options.' },
      ],
      accept: ['code'],
      skip_on: ['none'],
      answers: [],
      failed: 0,
      uncertain: 0,
      runs: [],
    },
  ],
});

describe('bodyOf', () => {
  it('names new questions and answers from their text, each once', () => {
    const scale = withType({ ...newQuestion(), question: 'How clear?' }, 'scale');
    scale.answers[1]!.description = 'Clear';
    scale.answers[2]!.description = 'Clear';
    const draft = newGrader();
    draft.questions = [{ ...newQuestion(), question: 'How clear?' }, scale];

    const [first, second] = bodyOf(draft).questions;

    expect(first).toEqual({
      name: 'how-clear',
      type: 'boolean',
      question: 'How clear?',
      expect: true,
    });
    expect(second!.name).toBe('how-clear-2');
    expect(second!.levels!.map((l) => l.name)).toEqual([
      'the-question-does-not-apply-to-this-run',
      'clear',
      'clear-2',
    ]);
    expect(second!.skip_on).toEqual(['the-question-does-not-apply-to-this-run']);
    expect(second!.accept).toEqual(['clear-2']);
  });

  it('keeps the added option out of the editor and keeps what it marks', () => {
    const draft = draftOf(detail());
    expect(draft.questions[0]!.answers.map((a) => a.name)).toEqual(['code', 'docs']);
    expect(draft.band).toBeNull();

    const body = bodyOf(draft);

    expect(body.threshold).toBeNull();
    expect(body.questions[0]).toMatchObject({ accept: ['code'], skip_on: ['none'] });
    expect(body.questions[0]!.options).toHaveLength(2);
  });
});

describe('makesNewVersion', () => {
  it('is true for what grades a run and false for the rest', () => {
    const saved = draftOf(detail());
    expect(makesNewVersion(saved, { ...saved, description: 'Other', minPassRate: '50' })).toBe(
      false,
    );
    expect(makesNewVersion(saved, { ...saved, model: 'openai/other' })).toBe(true);
  });
});

describe('words and numbers', () => {
  it('says what a pass is', () => {
    expect(passSentence(draftOf(detail()).questions[0]!)).toBe(
      'A run passes this question when the answer is “Code”. The question is left out when the answer is “None of the other options.”.',
    );
  });

  it('refuses numbers the request cannot carry', () => {
    const draft = { ...newGrader(), minPassRate: '9.5', band: { pass: '0.2', fail: '0.8' } };
    expect(numberProblems(draft).map((p) => p.field)).toEqual(['min_pass_rate', 'threshold']);
  });
});
