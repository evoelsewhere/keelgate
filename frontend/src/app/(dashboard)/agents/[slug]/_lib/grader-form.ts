// The state of the Grader editor, and its translation to and from the API's bodies.

import { deriveSlug } from '@keelgate/lib/slug';
import type {
  GraderAnswerOption,
  GraderBody,
  GraderDetail,
  GraderProblem,
  GraderQuestionBody,
  GraderQuestionType,
  GraderThreshold,
} from '@keelgate/shared/api';
import { quoted } from '../../_lib/grades';

/** The option the platform adds to every choice. */
export const NONE_OPTION = { name: 'none', description: 'None of the other options.' };
/** The band of a Grader that sets none. */
export const DEFAULT_BAND: GraderThreshold = { pass: 0.7, fail: 0.3 };

export interface AnswerDraft {
  /** Identifies the row while it is edited; it is not sent. */
  key: string;
  /** Empty for a new answer, which is named from its text when sent. */
  name: string;
  description: string;
  passes: boolean;
  skips: boolean;
}

export interface BandDraft {
  pass: string;
  fail: string;
}

export interface QuestionDraft {
  key: string;
  name: string;
  type: GraderQuestionType;
  question: string;
  expect: boolean;
  answers: AnswerDraft[];
  /** Whether the added "none" option of a choice passes or skips. */
  none: { passes: boolean; skips: boolean };
  /** Null for the Grader's band. */
  band: BandDraft | null;
}

export interface GraderDraft {
  name: string;
  description: string;
  model: string;
  minPassRate: string;
  appliesWhen: string;
  /** Null for the default band. */
  band: BandDraft | null;
  questions: QuestionDraft[];
}

let sequence = 0;
const nextKey = () => `k${++sequence}`;

export const newAnswer = (patch: Partial<AnswerDraft> = {}): AnswerDraft => ({
  key: nextKey(),
  name: '',
  description: '',
  passes: false,
  skips: false,
  ...patch,
});

export const newQuestion = (): QuestionDraft => ({
  key: nextKey(),
  name: '',
  type: 'boolean',
  question: '',
  expect: true,
  answers: [],
  none: { passes: false, skips: false },
  band: null,
});

export const newGrader = (): GraderDraft => ({
  name: '',
  description: '',
  model: '',
  minPassRate: '',
  appliesWhen: '',
  band: null,
  questions: [newQuestion()],
});

/** The question with another type, with blank answers where the type needs some. */
export function withType(q: QuestionDraft, type: GraderQuestionType): QuestionDraft {
  if (type === 'boolean' || q.answers.length > 0) return { ...q, type };
  const answers =
    type === 'choice'
      ? [newAnswer({ passes: true }), newAnswer()]
      : [
          newAnswer({ description: 'The question does not apply to this run', skips: true }),
          newAnswer(),
          newAnswer({ passes: true }),
        ];
  return { ...q, type, answers };
}

const bandDraft = (t: GraderThreshold): BandDraft => ({
  pass: String(t.pass),
  fail: String(t.fail),
});

const sameBand = (a: GraderThreshold, b: GraderThreshold) => a.pass === b.pass && a.fail === b.fail;

/** A saved Grader as the editor shows it. */
export function draftOf(g: GraderDetail): GraderDraft {
  return {
    name: g.name,
    description: g.description,
    model: g.model,
    minPassRate: g.min_pass_rate === null ? '' : String(g.min_pass_rate),
    appliesWhen: g.applies_when ?? '',
    band: sameBand(g.threshold, DEFAULT_BAND) ? null : bandDraft(g.threshold),
    questions: g.questions.map((q) => {
      const accept = new Set(q.accept);
      const skip = new Set(q.skip_on);
      const added = (a: GraderAnswerOption) =>
        q.type === 'choice' &&
        a.name === NONE_OPTION.name &&
        a.description === NONE_OPTION.description;
      return {
        key: nextKey(),
        name: q.name,
        type: q.type,
        question: q.question,
        expect: q.expect ?? true,
        answers: (q.options ?? q.levels ?? [])
          .filter((a) => !added(a))
          .map((a) => newAnswer({ ...a, passes: accept.has(a.name), skips: skip.has(a.name) })),
        none: { passes: accept.has(NONE_OPTION.name), skips: skip.has(NONE_OPTION.name) },
        band: q.threshold ? bandDraft(q.threshold) : null,
      };
    }),
  };
}

/** Gives each unnamed item a name from its text that no other item has. */
function named<T extends { name: string }>(
  items: T[],
  text: (item: T) => string,
  fallback: string,
  reserved: string[] = [],
): string[] {
  const taken = new Set([...reserved, ...items.map((i) => i.name)]);
  return items.map((item, index) => {
    if (item.name) return item.name;
    const base = deriveSlug(text(item), 40) || `${fallback}-${index + 1}`;
    let name = base;
    for (let n = 2; taken.has(name); n++) name = `${base}-${n}`;
    taken.add(name);
    return name;
  });
}

const bandOf = (band: BandDraft | null): GraderThreshold | null =>
  band && { pass: Number(band.pass), fail: Number(band.fail) };

function questionBody(q: QuestionDraft, name: string): GraderQuestionBody {
  const base = {
    name,
    type: q.type,
    question: q.question.trim(),
    ...(q.band && { threshold: bandOf(q.band) }),
  };
  if (q.type === 'boolean') return { ...base, expect: q.expect };
  const none = q.type === 'choice';
  const names = named(q.answers, (a) => a.description, q.type === 'choice' ? 'option' : 'level', [
    ...(none ? [NONE_OPTION.name] : []),
  ]);
  const answers = q.answers.map((a, i) => ({
    name: names[i]!,
    description: a.description.trim(),
  }));
  const marked = (mark: 'passes' | 'skips') => [
    ...names.filter((_, i) => q.answers[i]![mark]),
    ...(none && q.none[mark] ? [NONE_OPTION.name] : []),
  ];
  const skip = marked('skips');
  return {
    ...base,
    ...(none ? { options: answers } : { levels: answers }),
    accept: marked('passes'),
    ...(skip.length > 0 && { skip_on: skip }),
  };
}

export function bodyOf(d: GraderDraft): GraderBody {
  const names = named(d.questions, (q) => q.question, 'question');
  return {
    name: d.name,
    description: d.description.trim(),
    model: d.model,
    min_pass_rate: d.minPassRate.trim() === '' ? null : Number(d.minPassRate),
    threshold: bandOf(d.band),
    ...(d.appliesWhen.trim() && { applies_when: d.appliesWhen.trim() }),
    questions: d.questions.map((q, i) => questionBody(q, names[i]!)),
  };
}

/** Whether saving `next` over `saved` makes a new version: what grades a run differs. */
export function makesNewVersion(saved: GraderDraft, next: GraderDraft): boolean {
  const content = (d: GraderDraft) => {
    const { model, threshold, applies_when, questions } = bodyOf(d);
    return JSON.stringify([
      model,
      threshold ?? DEFAULT_BAND,
      applies_when ?? '',
      [...questions].sort((a, b) => a.name.localeCompare(b.name)),
    ]);
  };
  return content(saved) !== content(next);
}

/** What the browser can refuse: numbers the request could not carry. */
export function numberProblems(d: GraderDraft): GraderProblem[] {
  const problems: GraderProblem[] = [];
  const rate = d.minPassRate.trim();
  if (rate !== '' && !(/^\d{1,3}$/.test(rate) && Number(rate) <= 100))
    problems.push({
      question: null,
      field: 'min_pass_rate',
      message: 'Give a whole number from 0 to 100.',
    });
  const bad = (b: BandDraft | null) =>
    b !== null &&
    !(
      [b.pass, b.fail].every((v) => v.trim() !== '' && Number(v) >= 0 && Number(v) <= 1) &&
      Number(b.fail) < Number(b.pass)
    );
  const message = 'Give two numbers from 0 to 1, with fail below pass.';
  if (bad(d.band)) problems.push({ question: null, field: 'threshold', message });
  d.questions.forEach((q, i) => {
    if (bad(q.band)) problems.push({ question: i, field: 'threshold', message });
  });
  return problems;
}

const either = (answers: string[]) =>
  answers.length < 2
    ? quoted(answers)
    : `${quoted(answers.slice(0, -1))} or ${quoted(answers.slice(-1))}`;

/** What a pass of the question is, in words. */
export function passSentence(q: QuestionDraft): string {
  if (q.type === 'boolean')
    return `A run passes this question when the answer is ${q.expect ? 'yes' : 'no'}.`;
  const answers = [...q.answers, ...(q.type === 'choice' ? [{ ...NONE_OPTION, ...q.none }] : [])];
  const text = (mark: 'passes' | 'skips') =>
    answers.filter((a) => a[mark]).map((a) => a.description.trim() || 'an unnamed answer');
  const passes = text('passes');
  const skips = text('skips');
  return [
    passes.length
      ? `A run passes this question when the answer is ${either(passes)}.`
      : 'Mark the answers that pass.',
    skips.length ? `The question is left out when the answer is ${either(skips)}.` : '',
  ]
    .filter(Boolean)
    .join(' ');
}
