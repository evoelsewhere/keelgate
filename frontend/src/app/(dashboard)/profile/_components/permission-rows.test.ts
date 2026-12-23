import { describe, expect, it } from 'vitest';
import { permissionRows } from './permission-rows';

describe('permissionRows', () => {
  it('lists each resource once, with what may be done and every source', () => {
    const rows = permissionRows([
      { from: 'Role admin', scopes: ['platform:agents:read', 'platform:agents:write'] },
      { from: 'Direct grant', scopes: ['platform:agents:read', 'inference:invoke'], id: 'grt_1' },
    ]);
    expect(rows).toEqual([
      { resource: 'inference', can: 'invoke', from: ['Direct grant'], grantIds: ['grt_1'] },
      {
        resource: 'platform:agents',
        can: 'read, write',
        from: ['Role admin', 'Direct grant'],
        grantIds: ['grt_1'],
      },
    ]);
  });

  it('says "everything" for a wildcard and keeps a scope with no verb whole', () => {
    expect(permissionRows([{ from: 'Role owner', scopes: ['platform:*', 'admin'] }])).toEqual([
      { resource: 'admin', can: 'allowed', from: ['Role owner'], grantIds: [] },
      { resource: 'platform', can: 'everything', from: ['Role owner'], grantIds: [] },
    ]);
  });
});
