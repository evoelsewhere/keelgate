import { describe, expect, it } from 'vitest';
import { connectionWords, imageWarning, opensAnyHost, sizeWords } from './environment-words';

describe('sizeWords', () => {
  it.each([
    [{ cpu: '4', memory: '8Gi', disk: '20Gi' }, '4 CPU, 8 GB, 20 GB disk'],
    [{ cpu: '500m', memory: '512Mi', disk: '1Ti' }, '0.5 CPU, 512 MB, 1 TB disk'],
    [{ cpu: '2', memory: '', disk: '10Gi' }, '2 CPU, 10 GB disk'],
  ])('writes %o as %s', (size, words) => {
    expect(sizeWords(size)).toBe(words);
  });
});

describe('imageWarning', () => {
  it.each([
    ['image runs as user "0"; sandbox images run as uid 100', 'Runs as root'],
    ['image runs as user "root"; sandbox images run as uid 100', 'Runs as root'],
    ['image runs as user "app"; sandbox images run as uid 100', 'Runs as the wrong user'],
    [
      'image has no keelgate.base label; build it FROM keelgate-sandbox-base',
      'Not built on the base image',
    ],
    ['Not registered in this tenant.', 'Not registered'],
    ['image is 14Gi, over the 10Gi limit', 'Cannot be used'],
  ])('names "%s" as %s', (problem, words) => {
    expect(imageWarning(problem)).toBe(words);
  });
});

describe('what an environment opens', () => {
  it('is any host only for the host *', () => {
    expect(opensAnyHost(['api.github.com', '*'])).toBe(true);
    expect(opensAnyHost(['*.github.com'])).toBe(false);
  });

  it('names a connection with what it is limited to', () => {
    expect(connectionWords({ connection: 'github', actions: ['read'], resources: ['a/b'] })).toBe(
      'github (1 resource)',
    );
    expect(connectionWords({ connection: 'slack', actions: ['read'] })).toBe('slack');
  });
});
