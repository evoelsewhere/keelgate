/** What is different between two versions of an agent, in words. */

import { FRAMEWORK_LABELS } from '@keelgate/shared/agent-frameworks';
import { EFFORT_LABELS } from '@keelgate/shared/reasoning-effort';
import type { ConfigChange, ConfigField, ReasoningEffort } from '@keelgate/shared/api';

export const FIELD_LABEL: Record<ConfigField, string> = {
  instructions: 'Instructions',
  model: 'Model',
  reasoning_effort: 'Effort',
  framework: 'Harness',
  skills: 'Skills',
  mcp_tools: 'MCP tools',
  connectors: 'Connections',
  environments: 'Environments',
  hosts: 'Hosts',
  scopes: 'Scopes',
  software: 'Software',
  repository_content: 'What the repository brings',
  other: 'Other settings',
};

export const effortLabel = (effort: string): string =>
  effort ? (EFFORT_LABELS[effort as ReasoningEffort] ?? effort) : "the model's default";

const harness = (id: string) => FRAMEWORK_LABELS[id] ?? (id || 'none');

/** A skill that a run got: `source:path@commit`. */
const COMMIT = /@([^@]*)$/;
const skillName = (skill: string) => skill.replace(COMMIT, '');
const skillCommit = (skill: string) => COMMIT.exec(skill)?.[1] ?? '';

export interface ListChange {
  added: string[];
  removed: string[];
  /** Skills that are in both at another commit. */
  updated: { name: string; from: string; to: string }[];
}

/** The lists of a change. A skill that went from one commit to another is updated, not two entries. */
export function listsOf(change: ConfigChange): ListChange {
  const added = change.added ?? [];
  const removed = change.removed ?? [];
  if (change.field !== 'skills') return { added, removed, updated: [] };
  const before = new Map(removed.map((s) => [skillName(s), skillCommit(s)]));
  const updated = added.flatMap((s) => {
    const from = before.get(skillName(s));
    return from === undefined ? [] : [{ name: skillName(s), from, to: skillCommit(s) }];
  });
  const names = new Set(updated.map((u) => u.name));
  const rest = (skills: string[]) => skills.filter((s) => !names.has(skillName(s)));
  return { added: rest(added), removed: rest(removed), updated };
}

/** Whether the change holds more than its words say: a text to compare or a list. */
export function hasDetails(change: ConfigChange): boolean {
  return (
    change.field === 'instructions' ||
    (change.added?.length ?? 0) + (change.removed?.length ?? 0) > 0
  );
}

/** One change as a sentence without its full stop: "Model changed from X to Y". */
export function changeWords(change: ConfigChange): string {
  const before = change.before ?? '';
  const after = change.after ?? '';
  switch (change.field) {
    case 'instructions':
      return !before
        ? 'Instructions added'
        : !after
          ? 'Instructions removed'
          : 'Instructions changed';
    case 'model':
      return `Model changed from ${before || 'none'} to ${after || 'none'}`;
    case 'reasoning_effort':
      return `Effort changed from ${effortLabel(before)} to ${effortLabel(after)}`;
    case 'framework':
      return `Harness changed from ${harness(before)} to ${harness(after)}`;
    case 'repository_content':
      return `Use what the repository brings turned ${after === 'on' ? 'on' : 'off'}`;
    case 'other':
      return 'A limit or a setting of the install changed';
  }
  const { added, removed, updated } = listsOf(change);
  const counts = [
    added.length && `${added.length} added`,
    removed.length && `${removed.length} removed`,
    updated.length && `${updated.length} updated`,
  ].filter(Boolean);
  return `${FIELD_LABEL[change.field] ?? 'Other settings'}: ${counts.join(', ')}`;
}

/** "Instructions, model and skills" of a list of fields. */
export function fieldList(fields: ConfigField[]): string {
  const names = fields.map((f) => {
    const label = FIELD_LABEL[f] ?? f;
    return label.startsWith('MCP') ? label : label.charAt(0).toLowerCase() + label.slice(1);
  });
  return names.length > 1 ? `${names.slice(0, -1).join(', ')} and ${names.at(-1)}` : names.join('');
}
