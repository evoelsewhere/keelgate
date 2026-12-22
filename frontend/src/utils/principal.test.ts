import { describe, expect, it } from 'vitest';
import { agentNameFromPrincipalId } from './principal';

const agentId = 'agent:example/ci-failure-investigator';

describe('agentNameFromPrincipalId', () => {
  it('takes the name after the tenant of an agent principal ID', () => {
    expect(agentNameFromPrincipalId(agentId)).toBe('ci-failure-investigator');
  });

  it('returns undefined when the tenant or the name is missing', () => {
    expect(agentNameFromPrincipalId('agent:example')).toBeUndefined();
    expect(agentNameFromPrincipalId('agent:example/')).toBeUndefined();
    expect(agentNameFromPrincipalId('agent:/coder')).toBeUndefined();
  });

  it('returns undefined for extra path segments', () => {
    expect(agentNameFromPrincipalId(`${agentId}/sandbox/run-1`)).toBeUndefined();
  });

  it('returns undefined for an ID that is not an agent principal ID', () => {
    expect(agentNameFromPrincipalId('CgNkZXYSCmxvY2FsLWxkYXA')).toBeUndefined();
  });
});
