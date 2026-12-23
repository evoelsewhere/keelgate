import { describe, expect, it } from 'vitest';
import { appsAddress, integrationNameProblem, organizationProblem } from './github';

describe('the checks of the connect dialog', () => {
  it('take a resource name and refuse others', () => {
    expect(integrationNameProblem('github-acme')).toBeNull();
    for (const bad of ['', 'GitHub', '-a', 'a_b', 'a-', 'setups', 'a'.repeat(53)]) {
      expect(integrationNameProblem(bad)).not.toBeNull();
    }
  });

  it('take a GitHub organization name and refuse an address', () => {
    expect(organizationProblem('Example-Org')).toBeNull();
    for (const bad of ['', 'github.com/acme', 'a b', '../x']) {
      expect(organizationProblem(bad)).not.toBeNull();
    }
  });

  it('name the list of apps of an owner', () => {
    expect(appsAddress('')).toBe('https://github.com/settings/apps');
    expect(appsAddress('acme')).toBe('https://github.com/organizations/acme/settings/apps');
  });
});
