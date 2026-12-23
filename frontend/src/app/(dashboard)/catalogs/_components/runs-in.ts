/** @tier 3 — catalogs-scoped. What is said of a program wherever it can be accepted. */

import type { PluginUse } from '@keelgate/shared/api';
import { HARNESS_IDS, HARNESS_LABEL } from './plugin-words';

/** Said wherever a hook can be accepted, so that nobody takes one for a guard. */
export const HOOK_WARNING =
  'A hook is not a security barrier. If it fails or takes too long, the agent goes on.';

const DOWNLOADERS = new Set(['npx', 'uvx', 'bunx', 'pipx', 'dlx']);

/**
 * What a program runs that the plugin does not hold: the package a downloader fetches, or, where it
 * runs no file of the plugin, a command that nothing here shows. Null when its files are the story.
 */
export function outsideLine(words: string[], files: number): string | null {
  const at = words.findIndex((word) => DOWNLOADERS.has(word));
  const fetched = at < 0 ? undefined : words.slice(at + 1).find((w) => !/^(-|run$)/.test(w));
  if (fetched) return `It downloads and runs ${fetched}, which is not part of this plugin.`;
  return files
    ? null
    : `It runs no file of this plugin, so what ${words[0]} does is not shown here.`;
}

export function runsInLine(uses: PluginUse[]): string {
  const names = uses.filter((u) => u.state !== 'no').map((u) => HARNESS_LABEL[u.harness]);
  if (names.length === 0) return 'No harness here runs it.';
  if (names.length === 1) return `Runs in ${names[0]} only.`;
  const all = names.length === HARNESS_IDS.length;
  const list = `${names.slice(0, -1).join(', ')} and ${names.at(-1)}`;
  return `Runs in ${list}${all ? '.' : ' only.'}`;
}
