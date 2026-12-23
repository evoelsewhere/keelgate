import { describe, expect, it } from 'vitest';
import {
  budgetWords,
  connectionWords,
  grantedWords,
  loopWords,
  networkWords,
  runBudgetWords,
  toolWords,
} from './config-words';

describe('configuration in words', () => {
  it('names the hosts only where they are a list the agent is held to', () => {
    expect(networkWords('none', 'a.example.com')).toBe('No direct network access');
    expect(networkWords('open', '')).toBe('Any host');
    expect(networkWords('whitelist', ' a.example.com \n\nb.example.com')).toBe(
      'a.example.com, b.example.com',
    );
    expect(networkWords('whitelist', '')).toBe('No hosts listed');
  });

  it('counts the tools and the servers they are on', () => {
    expect(toolWords([])).toBe('None');
    expect(toolWords(['mcp:github:issues.get:use'])).toBe('1 tool on 1 server');
    expect(toolWords(['mcp:github:a:use', 'mcp:slack:b:use'])).toBe('2 tools on 2 servers');
  });

  it('counts the servers and the tools granted, or says that there are none', () => {
    expect(grantedWords(0, 0)).toBe('No tools granted yet');
    expect(grantedWords(1, 1)).toBe('1 server, 1 tool granted');
    expect(grantedWords(2, 14)).toBe('2 servers, 14 tools granted');
  });

  it('names a budget by what it caps', () => {
    expect(budgetWords('150', 'monthly')).toBe('$150 per month');
    expect(budgetWords('20', 'weekly')).toBe('$20 per week');
    expect(budgetWords('', 'monthly')).toBe('No cap');
    expect(runBudgetWords('4')).toBe('$4 per run');
    expect(runBudgetWords('')).toBe('No cap');
  });

  it('says what a connection is limited to', () => {
    expect(connectionWords({ connection: 'jira', actions: ['read'] })).toBe('jira: read');
    expect(
      connectionWords({ connection: 'github', actions: ['read', 'write'], resources: ['a/b'] }),
    ).toBe('github: read, write (limited to a/b)');
  });

  it('says that a loop limit left off takes the platform default', () => {
    expect(loopWords(false, '4', '8')).toBe('Platform default');
    expect(loopWords(true, '4', '8')).toBe('Warn after 4, pause after 8');
  });
});
