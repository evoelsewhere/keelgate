/** What a person types about a case, and the limits keelgate-agents holds it to. */

import type { CaseBody, CaseQuestion } from '@keelgate/shared/api';

const MAX_NAME = 120;
const MAX_MESSAGE = 32 * 1024;
const MAX_COMMAND = 8 * 1024;
export const MAX_QUESTIONS = 5;
const MAX_QUESTION = 500;

export type CaseProblems = Partial<
  Record<'name' | 'message' | 'prepare_command' | 'check_command' | 'questions', string>
>;

export const BLANK_CASE: CaseBody = {
  name: '',
  message: '',
  prepare_command: '',
  check_command: '',
  questions: [],
};

/** The content of a case without what the service adds to it. */
export const contentOf = (c: CaseBody): CaseBody => ({
  name: c.name,
  message: c.message,
  prepare_command: c.prepare_command,
  check_command: c.check_command,
  questions: c.questions.map(({ question, expect }): CaseQuestion => ({ question, expect })),
});

const bytes = (text: string) => new TextEncoder().encode(text).length;

export function caseProblems(c: CaseBody): CaseProblems {
  const problems: CaseProblems = {};
  const name = [...c.name.trim()].length;
  if (!name) problems.name = 'Required.';
  else if (name > MAX_NAME) problems.name = `Shorten it to ${MAX_NAME} characters.`;
  if (!c.message.trim()) problems.message = 'Required.';
  else if (bytes(c.message.trim()) > MAX_MESSAGE) problems.message = 'Shorten it to 32 KB.';
  if (bytes(c.prepare_command.trim()) > MAX_COMMAND)
    problems.prepare_command = 'Shorten it to 8 KB.';
  if (!c.check_command.trim())
    problems.check_command = 'Required. Without it nothing tells a pass from a failure.';
  else if (bytes(c.check_command.trim()) > MAX_COMMAND)
    problems.check_command = 'Shorten it to 8 KB.';
  const lengths = c.questions.map((q) => [...q.question.trim()].length);
  if (lengths.some((n) => n === 0)) problems.questions = 'Write the question or remove it.';
  else if (lengths.some((n) => n > MAX_QUESTION))
    problems.questions = `Shorten each question to ${MAX_QUESTION} characters.`;
  return problems;
}
