// Why a run ended without completing, in the words the console uses everywhere.

/** By the codes of keelgate-agents. Mirrors Go: events.Enum("run_error"). */
const RUN_ERRORS = {
  agent_error: 'The agent reported an error',
  empty_response: 'The model gave no answer',
  runner_error: 'The program that runs the agent failed',
  sandbox_lost: 'The sandbox was lost',
  loop_detected: 'Stopped for repeating itself',
  empty_turn: 'The agent ended without doing anything',
  subprocess_exit: 'The program that runs the agent ended',
  out_of_memory: 'Ran out of memory',
  budget_exhausted: 'Stopped at a budget',
  start_failed: 'Could not start',
  check_failed: 'The check before the agent failed',
  run_stalled: 'Went silent for too long',
  agent_deleted: 'The agent was deleted',
  background_tasks_ended: 'Background tasks took too long',
  unknown: 'No known reason was recorded',
} as const;

export type RunErrorCode = keyof typeof RUN_ERRORS;

export const isRunErrorCode = (code: string | null): code is RunErrorCode =>
  code !== null && Object.hasOwn(RUN_ERRORS, code);

/** The words for a code. One of a newer service is told by the code itself. */
export const runErrorWords = (code: string): string =>
  isRunErrorCode(code) ? RUN_ERRORS[code] : code.replaceAll('_', ' ');
