/** Mock answers of the software catalogue and the sizes, for stories and tests. */

import type { EnvironmentSizeReport, SoftwareCatalog, SoftwareEntry } from '@keelgate/shared/api';

const MIB = 2 ** 20;
const GIB = 2 ** 30;

type Draft = Partial<SoftwareEntry> &
  Pick<SoftwareEntry, 'name' | 'label' | 'group' | 'description' | 'usage'>;

function entry(
  draft: Draft,
  versions: [version: string, downloadMb: number, onHost?: boolean][],
): SoftwareEntry {
  return {
    kind: 'service',
    homepage: '',
    terms: '',
    terms_accepted: true,
    turned_off: false,
    enabled: true,
    default_version: versions[0]![0],
    versions: versions.map(([version, download_mb, on_host = false]) => ({
      version,
      download_mb,
      on_host,
    })),
    memory_bytes: 0,
    port: 0,
    variables: [],
    commands: [],
    uses: [],
    ...draft,
  };
}

const MYSQL_VARIABLES = ['DATABASE_URL', 'MYSQL_HOST', 'MYSQL_PWD', 'MYSQL_TCP_PORT'];

export const MOCK_SOFTWARE: SoftwareCatalog = {
  groups: [
    'databases',
    'search',
    'queues',
    'stand-ins',
    'browsers',
    'languages',
    'quality',
    'infrastructure',
    'documents',
  ],
  software: [
    entry(
      {
        name: 'postgresql',
        label: 'PostgreSQL',
        group: 'databases',
        description: 'SQL database, with pgvector.',
        memory_bytes: 512 * MIB,
        port: 5432,
        variables: ['DATABASE_URL', 'PGDATABASE', 'PGHOST', 'PGPASSWORD', 'PGUSER'],
        uses: ['postgresql-client'],
        usage:
          "Connect with $DATABASE_URL, or run psql, which is signed in. The database is empty: run the project's migrations first.",
      },
      [
        ['18', 174, true],
        ['17', 172],
      ],
    ),
    entry(
      {
        name: 'mysql',
        label: 'MySQL',
        group: 'databases',
        description: 'SQL database.',
        memory_bytes: 512 * MIB,
        port: 3306,
        variables: MYSQL_VARIABLES,
        uses: ['mysql-client'],
        usage: 'Connect with $DATABASE_URL. Use 127.0.0.1, not localhost.',
      },
      [
        ['8.4', 231],
        ['9', 263],
      ],
    ),
    entry(
      {
        name: 'redis',
        label: 'Redis',
        group: 'databases',
        description: 'In-memory key-value store.',
        memory_bytes: 128 * MIB,
        port: 6379,
        variables: ['REDIS_URL'],
        uses: ['redis-client'],
        usage: 'Connect with $REDIS_URL or run redis-cli. There is no password.',
      },
      [['8', 45]],
    ),
    entry(
      {
        name: 'mongodb',
        label: 'MongoDB',
        group: 'databases',
        description: 'Document database. Its server has the Server Side Public License.',
        memory_bytes: 768 * MIB,
        port: 27017,
        variables: ['MONGODB_URI', 'MONGODB_URL'],
        usage: "Connect with $MONGODB_URL from the project's driver.",
        turned_off: true,
        enabled: false,
      },
      [['8', 306]],
    ),
    entry(
      {
        name: 'sqlserver',
        label: 'SQL Server',
        group: 'databases',
        description: 'SQL database from Microsoft, Developer edition.',
        memory_bytes: 2 * GIB,
        port: 1433,
        variables: ['MSSQL_URL'],
        terms: 'https://www.microsoft.com/licensing/terms',
        terms_accepted: false,
        enabled: false,
        usage: 'Connect with $MSSQL_URL.',
      },
      [['2025', 620]],
    ),
    entry(
      {
        name: 'postgresql-client',
        label: 'PostgreSQL client',
        group: 'databases',
        kind: 'tool',
        description: 'psql, pg_dump and pg_restore.',
        commands: ['psql', 'pg_dump', 'pg_restore'],
        usage: 'psql is on the PATH.',
      },
      [['18', 25, true]],
    ),
    entry(
      {
        name: 'redis-client',
        label: 'Redis client',
        group: 'databases',
        kind: 'tool',
        description: 'redis-cli.',
        commands: ['redis-cli'],
        usage: 'redis-cli is on the PATH.',
      },
      [['8', 10]],
    ),
    entry(
      {
        name: 'mysql-client',
        label: 'MySQL client',
        group: 'databases',
        kind: 'tool',
        description: 'mysql and mysqldump.',
        commands: ['mysql', 'mysqldump'],
        usage: 'mysql is on the PATH.',
      },
      [['9', 30]],
    ),
    entry(
      {
        name: 'mailpit',
        label: 'Mailpit',
        group: 'stand-ins',
        description: 'Catches e-mail, and shows it over an API.',
        memory_bytes: 128 * MIB,
        port: 1025,
        variables: ['MAILPIT_URL', 'SMTP_HOST', 'SMTP_PORT', 'SMTP_URL'],
        usage: 'Send to $SMTP_URL and read the mail at $MAILPIT_URL.',
      },
      [['1.35', 15]],
    ),
    entry(
      {
        name: 'chromium',
        label: 'Chromium',
        group: 'browsers',
        kind: 'tool',
        description: 'Browser for Playwright, with its libraries and fonts.',
        usage: 'Playwright 1.66 finds the browser. Do not run playwright install.',
      },
      [['1.66', 419]],
    ),
    entry(
      {
        name: 'node',
        label: 'Node.js',
        group: 'languages',
        kind: 'tool',
        description: 'JavaScript runtime with npm and pnpm.',
        commands: ['node', 'npm', 'pnpm'],
        usage: 'node, npm and pnpm are on the PATH.',
      },
      [
        ['24', 58],
        ['22', 55],
      ],
    ),
    entry(
      {
        name: 'java',
        label: 'Java',
        group: 'languages',
        kind: 'tool',
        description: 'JDK with Maven and Gradle.',
        commands: ['java', 'javac', 'mvn', 'gradle'],
        usage: 'java, mvn and gradle are on the PATH.',
      },
      [['21', 220]],
    ),
  ],
  templates: [
    {
      name: 'web-app',
      label: 'Web app',
      description: 'Node, a browser, PostgreSQL and Redis.',
      sandbox_image: 'keelgate-base',
      size: 'large',
      software: [{ name: 'node' }, { name: 'chromium' }, { name: 'postgresql' }, { name: 'redis' }],
    },
    {
      name: 'go-service',
      label: 'Go service',
      description: 'Go with PostgreSQL and Redis.',
      sandbox_image: 'acme-go',
      size: 'medium',
      software: [{ name: 'postgresql' }, { name: 'redis' }],
    },
    {
      name: 'java-service',
      label: 'Java service',
      description: 'Java with PostgreSQL.',
      sandbox_image: 'keelgate-base',
      size: 'large',
      software: [{ name: 'java' }, { name: 'postgresql' }],
    },
    {
      name: 'data',
      label: 'Data work',
      description: 'Python with PostgreSQL.',
      sandbox_image: 'keelgate-base',
      size: 'medium',
      software: [{ name: 'postgresql' }],
    },
  ],
};

const preset = (
  name: 'small' | 'medium' | 'large' | 'x-large',
  label: string,
  [cpu, memory, disk]: [string, string, string],
  atOnce: number,
  reason = '',
) => ({
  name,
  label,
  size: { cpu, memory, disk },
  fits: reason === '',
  reason,
  at_once: atOnce,
});

/** A server of 12 CPUs and 16 GB, of which 14 GB is for agents. */
export const MOCK_SIZE_REPORT: EnvironmentSizeReport = {
  default: { cpu: '2', memory: '4Gi', disk: '10Gi' },
  max: { cpu: '12', memory: '13Gi', disk: '40Gi' },
  automatic: { cpu: true, memory: true, disk: true },
  presets: [
    preset('small', 'Small', ['1', '2Gi', '5Gi'], 4),
    preset('medium', 'Medium', ['2', '4Gi', '10Gi'], 2),
    preset('large', 'Large', ['4', '8Gi', '20Gi'], 1),
    preset(
      'x-large',
      'X-Large',
      ['8', '16Gi', '40Gi'],
      0,
      'Needs 16 GB of memory, and the largest size on this server is 13 GB.',
    ),
  ],
  server: {
    known: true,
    cpus: 12,
    memory_bytes: 16 * GIB,
    agent_memory_bytes: 14 * GIB,
    free_memory_bytes: 9 * GIB,
    agent_container_bytes: GIB,
    disk_limit: 'not_enforced',
  },
};

/** Before the engine's figures are read. */
export const UNKNOWN_SIZE_REPORT: EnvironmentSizeReport = {
  ...MOCK_SIZE_REPORT,
  max: { cpu: '2', memory: '4Gi', disk: '10Gi' },
  presets: [
    preset('small', 'Small', ['1', '2Gi', '5Gi'], 0),
    preset('medium', 'Medium', ['2', '4Gi', '10Gi'], 0),
    preset('large', 'Large', ['4', '8Gi', '20Gi'], 0, 'Needs 4 CPUs, and the largest size is 2.'),
    preset('x-large', 'X-Large', ['8', '16Gi', '40Gi'], 0, 'Needs 8 CPUs, and the largest size is 2.'),
  ],
  server: {
    known: false,
    cpus: 0,
    memory_bytes: 0,
    agent_memory_bytes: 0,
    free_memory_bytes: 0,
    agent_container_bytes: GIB,
    disk_limit: 'unknown',
  },
};
