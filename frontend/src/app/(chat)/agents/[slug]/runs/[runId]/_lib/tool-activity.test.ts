import { describe, expect, it } from 'vitest';
import type { ToolCall } from '../_types';
import { describeTool, policyDenial } from './tool-activity';

function call(
  name: string,
  input: Record<string, unknown>,
  over: Partial<ToolCall> = {},
): ToolCall {
  return { id: `${name}-${Math.random()}`, name, input, status: 'done', result: '', ...over };
}

describe('describeTool', () => {
  it.each([
    ['Bash', { command: 'go test ./...\necho done' }, 'command', 'Ran', 'go test ./...'],
    ['Read', { file_path: '/w/AGENTS.md' }, 'read', 'Read', '/w/AGENTS.md'],
    ['Edit', { file_path: '/w/a.go' }, 'write', 'Edited', '/w/a.go'],
    ['Grep', { pattern: 'TODO', path: 'src' }, 'search', 'Searched', 'TODO in src'],
    [
      'Agent',
      { description: 'find big files', prompt: 'long' },
      'agent',
      'Subagent',
      'find big files',
    ],
    [
      'mcp__github__get_pull_request',
      { owner: 'evoelsewhere', pull_number: 42 },
      'mcp',
      'GitHub, get pull request',
      'evoelsewhere #42',
    ],
    ['mcp__runtime__provision_sandbox', {}, 'platform', 'provision sandbox', ''],
  ])('%s', (name, input, kind, label, target) => {
    expect(describeTool(name, input)).toMatchObject({ kind, label, target });
  });
});

describe('policyDenial', () => {
  it('names the host a command reached for', () => {
    const tool = call(
      'Bash',
      { command: 'curl -s https://api.github.com/repos/grafana/loki/releases' },
      { result: '{"code":"forbidden","message":"egress denied"}' },
    );
    expect(policyDenial(tool)).toEqual({ blocked: 'api.github.com' });
  });

  it('names the MCP tool the gateway refused', () => {
    const tool = call(
      'mcp__github__merge',
      {},
      { status: 'error', result: 'tool not permitted (deny)' },
    );
    expect(policyDenial(tool)).toEqual({ blocked: 'GitHub, merge' });
  });

  const TEXT = 'A call that policy forbids is denied by policy and logged as "egress denied".';
  it.each([
    ['Read', { file_path: 'POLICY.md' }],
    ['Grep', { pattern: 'policy' }],
    ['Edit', { file_path: 'POLICY.md' }],
    ['WebSearch', { query: 'policy' }],
    ['Agent', { description: 'read the policy' }],
    ['mcp__github__get_file_contents', { path: 'POLICY.md' }],
  ])('does not take what a %s that succeeded brought back for a refusal', (name, input) => {
    expect(policyDenial(call(name, input, { result: TEXT }))).toBeNull();
  });

  it('does not take a printed text about policy for the answer of the proxy', () => {
    const result = 'A call that policy forbids is denied by policy and logged.';
    expect(policyDenial(call('Bash', { command: 'cat POLICY.md' }, { result }))).toBeNull();
  });

  it('ignores ordinary results', () => {
    expect(policyDenial(call('Bash', {}, { result: 'all good' }))).toBeNull();
  });
});

describe('describeTool across runtimes', () => {
  it.each([
    // Codex
    [
      'commandExecution',
      { command: 'ls /usr | wc -l', cwd: '/w' },
      'command',
      'Ran',
      'ls /usr | wc -l',
    ],
    [
      'fileChange',
      { changes: [{ path: 'a.go' }, { path: 'b.go' }, { path: 'c.go' }] },
      'write',
      'Changed files',
      'a.go, b.go +1',
    ],
    [
      'spawnAgent',
      { prompt: 'count files\nthen report', receiver_thread_ids: [] },
      'agent',
      'Subagent',
      'count files',
    ],
    ['wait', { prompt: null, receiver_thread_ids: ['t1'] }, 'other', 'Waited for', '1 subagent'],
    ['webSearch', { query: 'keelgate identity' }, 'web', 'Searched the web', 'keelgate identity'],
    ['mcp__runtime__provision_sandbox', {}, 'platform', 'provision sandbox', ''],
    // Evo
    ['bash', { command: 'echo a' }, 'command', 'Ran', 'echo a'],
    ['read', { path: 'AGENTS.md' }, 'read', 'Read', 'AGENTS.md'],
    ['write', { path: 'a.txt', content: 'x' }, 'write', 'Wrote', 'a.txt'],
    ['edit', { path: 'a.go', edits: [{ oldText: 'a', newText: 'b' }] }, 'write', 'Edited', 'a.go'],
    ['agent', { description: 'look', prompt: 'Run ls' }, 'agent', 'Subagent', 'look'],
    ['skill', { name: 'review' }, 'other', 'Used skill', 'review'],
    ['message_agent', { message: 'go on' }, 'other', 'Messaged', 'subagent'],
  ])('%s', (name, input, kind, label, target) => {
    expect(describeTool(name, input)).toMatchObject({ kind, label, target });
  });

  it('summarises object arguments instead of printing [object Object]', () => {
    const d = describeTool('mcp__github__create_issue', {
      repo: { owner: 'o', name: 'n' },
      labels: ['a', 'b'],
      draft: true,
    });
    expect(d.target).toBe('repo: {owner, name} labels: 2 items');
    expect(d.target).not.toContain('[object Object]');
    expect(describeTool('someTool', { nested: { a: 1 } }).target).toBe('nested: {a}');
  });
});

describe('numeric argument formatting', () => {
  it('prefixes # only for keys ending in number or id', () => {
    expect(describeTool('Custom', { issue_number: 7 }).target).toBe('#7');
    expect(describeTool('Custom', { user_id: 9 }).target).toBe('#9');
    expect(describeTool('Custom', { number_of_items: 5 }).target).toBe('5');
  });
});
