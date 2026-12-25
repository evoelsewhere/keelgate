/** @tier 3 — catalogs-scoped. The words for a plugin's parts, harnesses and state, shared with the agent and run pages. */

import type {
  HarnessId,
  PluginComponentKind,
  PluginCounts,
  PluginProgramCounts,
} from '@keelgate/shared/api';
import { FRAMEWORK_LABELS } from '@keelgate/shared/agent-frameworks';
import { plural } from './skill-format';

export type PartKind = PluginComponentKind | 'skill';

export const HARNESS_IDS: readonly HarnessId[] = ['claude-code', 'codex', 'opencode', 'evo'];

export const HARNESS_LABEL: Record<HarnessId, string> = FRAMEWORK_LABELS;

/** The names the files of a plugin have. Every one takes an s. */
const KIND_WORDS: Record<PartKind, string> = {
  skill: 'skill',
  command: 'command',
  agent: 'agent',
  rule: 'rule',
  hook: 'hook',
  mcp_server: 'server',
  lsp_server: 'language server',
  output_style: 'output style',
  app: 'ChatGPT app',
  extension: 'extension',
  theme: 'theme',
  monitor: 'monitor',
  workflow: 'workflow',
  bin: 'shell program',
  channel: 'channel',
  eval: 'eval',
  mod: 'mod',
  other: 'other part',
};

/** The kinds a person knows by name, in the order they are told. */
export const MAIN_KINDS = [
  'skill',
  'command',
  'agent',
  'rule',
  'hook',
  'mcp_server',
] as const satisfies readonly PartKind[];

export const kindName = (kind: PartKind) => KIND_WORDS[kind] ?? kind;

/** The heading of a list of one kind: "Commands". */
export function kindTitle(kind: PartKind): string {
  const many = `${kindName(kind)}s`;
  return many.charAt(0).toUpperCase() + many.slice(1);
}

export const kindCount = (n: number, kind: PartKind) => plural(n, kindName(kind));

/** "2 skills, 3 commands, 1 server". Parts no harness uses are counted together. */
export function holdsLine(counts: PluginCounts | undefined): string {
  if (!counts) return '';
  const main: readonly string[] = MAIN_KINDS;
  const rest = Object.entries(counts).reduce(
    (sum, [kind, n]) => (main.includes(kind) ? sum : sum + (n ?? 0)),
    0,
  );
  const words = MAIN_KINDS.flatMap((kind) => {
    const n = counts[kind];
    return n ? [kindCount(n, kind)] : [];
  });
  if (rest) words.push(kindCount(rest, 'other'));
  return words.join(', ');
}

export interface PluginState {
  status: 'degraded' | 'pending' | 'idle';
  words: string;
}

/** What of a plugin asks for a person, the most urgent first. */
export function pluginStates(plugin: {
  programs?: PluginProgramCounts;
  servers?: { total: number; connected: number; changed: number };
  updateAvailable?: boolean;
}): PluginState[] {
  const states: PluginState[] = [];
  const waiting = plugin.programs ? plugin.programs.total - plugin.programs.accepted : 0;
  if (waiting > 0) {
    states.push({
      status: 'degraded',
      words: `${plural(waiting, 'program')} to accept`,
    });
  }
  const { total = 0, connected = 0, changed = 0 } = plugin.servers ?? {};
  if (changed > 0) {
    states.push({ status: 'degraded', words: `${plural(changed, 'server')} changed` });
  }
  const open = total - connected - changed;
  if (open > 0) states.push({ status: 'idle', words: `${plural(open, 'server')} to connect` });
  if (plugin.updateAvailable) states.push({ status: 'pending', words: 'Update available' });
  return states;
}
