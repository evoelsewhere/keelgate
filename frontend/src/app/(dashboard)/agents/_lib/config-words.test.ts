import { describe, expect, it } from 'vitest';
import { connectionWords, loopWords, networkWords } from './config-words';

describe('configuration in words', () => {
  it('names the hosts only where they are a list the agent is held to', () => {
    expect(networkWords('none', 'a.example.com')).toBe('No direct network access');
    expect(networkWords('open', '')).toBe('Any host');
    expect(networkWords('whitelist', ' a.example.com \n\nb.example.com')).toBe(
      'a.example.com, b.example.com',
    );
    expect(networkWords('whitelist', '')).toBe('No hosts listed');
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
