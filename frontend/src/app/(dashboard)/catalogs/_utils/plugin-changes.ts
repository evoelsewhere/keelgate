/** What an update does to a plugin's parts, from the plugin as it is and the plugin as previewed. */

import type {
  PluginDetail,
  PluginDetailComponent,
  PluginServerAddress,
  SkillDraftPlugin,
} from '@keelgate/shared/api';

export interface PartChange {
  status: 'added' | 'changed' | 'removed';
  part: PluginDetailComponent;
}

/** What a part is defined as; where its text starts and who accepted it are not part of that. */
function definition(part: PluginDetailComponent): string {
  const { description, problem, command, agent, rule, hook, server } = part;
  return JSON.stringify(
    [description, problem, command, agent, rule, hook, server],
    (key, value: unknown) => (key === 'bodyStart' ? undefined : value),
  );
}

/** Without the current plugin, only what the changed files hold can be told. */
export function partChanges(current: PluginDetail | null, next: SkillDraftPlugin): PartChange[] {
  const files = new Map((next.changes ?? []).map((c) => [c.path, c.status]));
  const parts = next.components ?? [];
  if (!current) {
    return parts.flatMap((part) => {
      const status = files.get(part.file);
      return status ? [{ status, part }] : [];
    });
  }
  const before = new Map(current.components.map((c) => [c.id, c]));
  const after = new Set(parts.map((c) => c.id));
  return [
    ...parts.flatMap<PartChange>((part) => {
      const old = before.get(part.id);
      if (!old) return [{ status: 'added', part }];
      // A file of texts is one part; a file of hooks or servers holds several.
      const text = !!(part.command || part.agent || part.rule);
      const edited = definition(old) !== definition(part) || (text && files.has(part.file));
      return edited ? [{ status: 'changed', part }] : [];
    }),
    ...current.components
      .filter((c) => !after.has(c.id))
      .map<PartChange>((part) => ({ status: 'removed', part })),
  ];
}

/** Programs whose acceptance this version ends, by id. A removed one ends too. */
export function endingAcceptances(
  current: PluginDetail | null,
  next: SkillDraftPlugin,
): Set<string> {
  const after = new Map((next.components ?? []).map((c) => [c.id, c]));
  const accepted = (current?.components ?? []).filter((c) => c.acceptance?.accepted);
  return new Set([
    ...accepted.filter((c) => !after.get(c.id)?.acceptance?.accepted).map((c) => c.id),
    ...(next.components ?? []).filter((c) => c.acceptance?.outdated).map((c) => c.id),
  ]);
}

const address = (part: PluginDetailComponent): PluginServerAddress | null => {
  const server = part.filled ?? part.server;
  return server?.url ? { url: server.url, headers: server.headers } : null;
};

const written = ({ url, headers }: PluginServerAddress) =>
  JSON.stringify([url, (headers ?? []).map((h) => [h.name, h.value, h.prefix, h.credential])]);

/** Remote servers that get another address or other headers. */
export function movedServers(current: PluginDetail | null, next: SkillDraftPlugin) {
  const before = new Map((current?.components ?? []).map((c) => [c.id, c]));
  return (next.components ?? []).flatMap((part) => {
    const old = before.get(part.id);
    const from = old && address(old);
    const to = address(part);
    return from && to && written(from) !== written(to) ? [{ name: part.name, from, to }] : [];
  });
}
