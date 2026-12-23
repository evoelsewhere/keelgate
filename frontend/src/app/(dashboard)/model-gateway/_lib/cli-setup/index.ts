/** The one command that connects a coding tool to the gateway. */
import { setupPlan, type SetupInput } from './plan';
import { posixCommand } from './posix';
import { powershellCommand, type UserEnvironment } from './windows';

export { TOOL_LABELS } from './plan';
export type { CliSystem, CliTool, SetupInput } from './plan';
export type { UserEnvironment } from './windows';

export interface CommandOptions {
  /** A test's stand-in for the person's Windows environment variables. */
  userEnvironment?: UserEnvironment;
}

export function buildCommand(input: SetupInput, options: CommandOptions = {}): string {
  const plan = setupPlan(input);
  return input.system === 'windows'
    ? powershellCommand(plan, options.userEnvironment)
    : posixCommand(plan);
}
