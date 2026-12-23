import { describe, expect, it } from 'vitest';
import { MOCK_SOFTWARE } from '../_components/software-mock-data';
import {
  blocked,
  clash,
  currentVersions,
  downloadTotal,
  entryOf,
  grouped,
  guidePreview,
  resolve,
  sameSelection,
  selectionProblem,
  softwareBytes,
  toggle,
} from './software-rules';

const entry = (name: string) => entryOf(MOCK_SOFTWARE, name)!;
const MIB = 2 ** 20;

describe('resolve', () => {
  it('brings the tools an entry uses, once', () => {
    const items = resolve([{ name: 'postgresql' }, { name: 'redis' }], MOCK_SOFTWARE);
    expect(items.map((i) => [i.entry.name, i.implicit])).toEqual([
      ['postgresql', false],
      ['redis', false],
      ['postgresql-client', true],
      ['redis-client', true],
    ]);
  });
});

describe('memory and download', () => {
  it('adds the memory of services, their own limit when raised, and none for tools', () => {
    expect(softwareBytes([{ name: 'postgresql' }, { name: 'java' }], MOCK_SOFTWARE)).toBe(
      512 * MIB,
    );
    expect(
      softwareBytes([{ name: 'postgresql', memory: '2Gi' }, { name: 'redis' }], MOCK_SOFTWARE),
    ).toBe(2176 * MIB);
  });

  it('counts what the server does not hold yet', () => {
    // PostgreSQL 18 and its client are on the server. Version 17 is not.
    expect(downloadTotal([{ name: 'postgresql', version: '18' }], MOCK_SOFTWARE)).toBe(0);
    expect(downloadTotal([{ name: 'postgresql', version: '17' }], MOCK_SOFTWARE)).toBe(172);
    expect(downloadTotal([{ name: 'mailpit' }], MOCK_SOFTWARE)).toBe(15);
  });
});

describe('what cannot run together', () => {
  it('names the port two services need', () => {
    expect(clash(entry('mysql'), [{ name: 'mysql' }], MOCK_SOFTWARE)).toBeNull();
    const two = { ...MOCK_SOFTWARE };
    two.software = [...two.software, { ...entry('mysql'), name: 'mariadb', label: 'MariaDB' }];
    expect(clash(entryOf(two, 'mariadb')!, [{ name: 'mysql' }], two)).toBe(
      'Uses port 3306, as MySQL does.',
    );
  });

  it('names the variable two entries set', () => {
    expect(clash(entry('mysql'), [{ name: 'postgresql' }], MOCK_SOFTWARE)).toBe(
      'Sets DATABASE_URL, as PostgreSQL does.',
    );
    expect(clash(entry('redis'), [{ name: 'postgresql' }], MOCK_SOFTWARE)).toBeNull();
  });

  it('says why a chosen entry cannot be saved', () => {
    expect(blocked(entry('mongodb'))).toBe('off');
    expect(blocked(entry('sqlserver'))).toBe('terms');
    expect(blocked(entry('redis'))).toBeNull();
    expect(selectionProblem({ name: 'mongodb' }, [{ name: 'mongodb' }], MOCK_SOFTWARE)).toBe(
      'MongoDB is turned off.',
    );
    expect(selectionProblem({ name: 'sqlserver' }, [{ name: 'sqlserver' }], MOCK_SOFTWARE)).toBe(
      'The terms of SQL Server are not accepted.',
    );
  });
});

describe('choices', () => {
  it('adds an entry at its default version and takes it away', () => {
    const one = toggle([], entry('node'));
    expect(one).toEqual([{ name: 'node', version: '24' }]);
    expect(toggle(one, entry('node'))).toEqual([]);
  });

  it('moves a version the catalogue dropped to the default, and keeps unknown names', () => {
    expect(
      currentVersions(
        [
          { name: 'postgresql', version: '16' },
          { name: 'custom/search', version: '2' },
        ],
        MOCK_SOFTWARE,
      ),
    ).toEqual([
      { name: 'postgresql', version: '18' },
      { name: 'custom/search', version: '2' },
    ]);
  });

  it('compares choices without their order', () => {
    const a = [{ name: 'redis' }, { name: 'node', version: '22' }];
    expect(sameSelection(a, [...a].reverse())).toBe(true);
    expect(sameSelection(a, [{ name: 'redis' }, { name: 'node', version: '24' }])).toBe(false);
  });

  it('puts a team’s own services in their own group, last', () => {
    const own = {
      ...MOCK_SOFTWARE,
      software: [...MOCK_SOFTWARE.software, { ...entry('redis'), name: 'custom/search' }],
    };
    expect(grouped(own, '').at(-1)).toMatchObject({ label: 'Your services' });
    expect(grouped(own, 'browser').map((g) => g.label)).toEqual(['Browsers']);
  });
});

describe('guidePreview', () => {
  it('reads as the API writes it, with the names of variables', () => {
    const text = guidePreview([{ name: 'postgresql', version: '18' }], MOCK_SOFTWARE);
    expect(text).toContain('## PostgreSQL 18 on localhost:5432');
    expect(text).toContain('Variables: DATABASE_URL');
    expect(text).toContain('## PostgreSQL client 18\nCommands: psql');
    expect(text).toContain("take the place of a project's Compose file");
    expect(guidePreview([], MOCK_SOFTWARE)).toBe('');
  });
});
