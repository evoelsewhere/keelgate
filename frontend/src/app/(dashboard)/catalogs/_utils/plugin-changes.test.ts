import { describe, expect, it } from 'vitest';
import type { SkillDraftPlugin } from '@keelgate/shared/api';
import { CLAUDE_PLUGIN } from '../_components/plugin-story-fixtures';
import { endingAcceptances, movedServers, partChanges } from './plugin-changes';

const next = (over: Partial<SkillDraftPlugin>) =>
  ({ components: CLAUDE_PLUGIN.components, changes: [], ...over }) as SkillDraftPlugin;

const without = (id: string) => CLAUDE_PLUGIN.components.filter((c) => c.id !== id);

describe('partChanges', () => {
  it('tells nothing for the same plugin, and ignores where a text starts', () => {
    const moved = CLAUDE_PLUGIN.components.map((c) =>
      c.command ? { ...c, command: { ...c.command, bodyStart: c.command.bodyStart + 3 } } : c,
    );

    expect(partChanges(CLAUDE_PLUGIN, next({ components: moved }))).toEqual([]);
  });

  it('names added, changed and removed parts', () => {
    const extra = { ...CLAUDE_PLUGIN.components[0]!, id: 'command:new', name: 'new' };
    const changes = partChanges(
      CLAUDE_PLUGIN,
      next({
        components: [...without('rule:typescript'), extra],
        changes: [{ path: 'commands/review-pr.md', status: 'changed' }],
      }),
    );

    expect(changes.map((c) => [c.status, c.part.id])).toEqual([
      ['changed', 'command:review-pr'],
      ['added', 'command:new'],
      ['removed', 'rule:typescript'],
    ]);
  });

  it('goes by the changed files when the current plugin cannot be read', () => {
    const changes = partChanges(
      null,
      next({ changes: [{ path: 'agents/tester.md', status: 'added' }] }),
    );

    expect(changes.map((c) => c.part.id)).toEqual(['agent:tester']);
  });
});

describe('endingAcceptances', () => {
  it('holds an accepted program that the new version does not keep accepted', () => {
    const components = without('hook:PreToolUse-1');

    expect(endingAcceptances(CLAUDE_PLUGIN, next({ components }))).toContain('hook:PreToolUse-1');
    expect(endingAcceptances(CLAUDE_PLUGIN, next({}))).not.toContain('hook:PreToolUse-1');
  });
});

describe('movedServers', () => {
  it('names a server with another address', () => {
    const components = CLAUDE_PLUGIN.components.map((c) =>
      c.id === 'mcp_server:tracker'
        ? { ...c, server: { ...c.server!, url: 'https://new.example.com/mcp' } }
        : c,
    );

    expect(movedServers(CLAUDE_PLUGIN, next({ components }))).toMatchObject([
      { name: 'tracker', to: { url: 'https://new.example.com/mcp' } },
    ]);
  });
});
