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

/** A copy of the catalogue of services.yaml, tools.yaml and templates.yaml, for stories and tests. */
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
        usage:
          "Connect with $DATABASE_URL, or run psql, which is signed in. The database is empty: run the project's migrations first. CREATE EXTENSION vector enables pgvector.",
        memory_bytes: 536870912,
        port: 5432,
        variables: ['DATABASE_URL', 'PGDATABASE', 'PGHOST', 'PGPASSWORD', 'PGUSER'],
        uses: ['postgresql-client'],
      },
      [
        ['18', 174, true],
        ['17', 172, false],
      ],
    ),
    entry(
      {
        name: 'mysql',
        label: 'MySQL',
        group: 'databases',
        description: 'SQL database.',
        usage:
          'Connect with $DATABASE_URL, or run mysql -u dev dev, which takes the password from MYSQL_PWD. Use 127.0.0.1, not localhost, which means a socket here. The database is empty.',
        memory_bytes: 536870912,
        port: 3306,
        variables: ['DATABASE_URL', 'MYSQL_HOST', 'MYSQL_PWD', 'MYSQL_TCP_PORT'],
        uses: ['mysql-client'],
      },
      [
        ['8.4', 231, false],
        ['9', 263, false],
      ],
    ),
    entry(
      {
        name: 'mariadb',
        label: 'MariaDB',
        group: 'databases',
        description: 'SQL database, compatible with MySQL.',
        usage:
          'Connect with $DATABASE_URL, or run mysql -u dev dev, which takes the password from MYSQL_PWD. Use 127.0.0.1, not localhost, which means a socket here. The database is empty.',
        memory_bytes: 536870912,
        port: 3306,
        variables: ['DATABASE_URL', 'MYSQL_HOST', 'MYSQL_PWD', 'MYSQL_TCP_PORT'],
        uses: ['mysql-client'],
      },
      [['11.8', 104, false]],
    ),
    entry(
      {
        name: 'redis',
        label: 'Redis',
        group: 'databases',
        description: 'In-memory key-value store.',
        usage: 'Connect with $REDIS_URL or run redis-cli. There is no password.',
        memory_bytes: 134217728,
        port: 6379,
        variables: ['REDIS_URL'],
        uses: ['redis-client'],
      },
      [['8', 45, true]],
    ),
    entry(
      {
        name: 'mongodb',
        label: 'MongoDB',
        group: 'databases',
        description: 'Document database. Its server has the Server Side Public License.',
        usage:
          "Connect with $MONGODB_URL from the project's driver. There is no password and no mongosh here.",
        memory_bytes: 805306368,
        port: 27017,
        variables: ['MONGODB_URI', 'MONGODB_URL'],
        turned_off: true,
        enabled: false,
      },
      [['8', 306, false]],
    ),
    entry(
      {
        name: 'clickhouse',
        label: 'ClickHouse',
        group: 'databases',
        description: 'Column database for analytics.',
        usage:
          "HTTP is on $CLICKHOUSE_URL and the native protocol on localhost:9000, user dev. There is no clickhouse-client here: use curl or the project's driver.",
        memory_bytes: 1073741824,
        port: 8123,
        variables: [
          'CLICKHOUSE_DATABASE',
          'CLICKHOUSE_HOST',
          'CLICKHOUSE_PASSWORD',
          'CLICKHOUSE_URL',
          'CLICKHOUSE_USER',
        ],
      },
      [['26.8', 281, false]],
    ),
    entry(
      {
        name: 'opensearch',
        label: 'OpenSearch',
        group: 'search',
        description: 'Search and vector engine, compatible with much of the Elasticsearch API.',
        usage:
          'Plain HTTP on $OPENSEARCH_URL, without a password. One node: create indexes with number_of_replicas 0 to keep them green.',
        memory_bytes: 1610612736,
        port: 9200,
        variables: ['OPENSEARCH_URL'],
      },
      [['3', 1161, false]],
    ),
    entry(
      {
        name: 'qdrant',
        label: 'Qdrant',
        group: 'search',
        description: 'Vector database.',
        usage: 'REST on $QDRANT_URL and gRPC on localhost:6334, without an API key.',
        memory_bytes: 536870912,
        port: 6333,
        variables: ['QDRANT_URL'],
      },
      [['1.21', 75, false]],
    ),
    entry(
      {
        name: 'rabbitmq',
        label: 'RabbitMQ',
        group: 'queues',
        description: 'Message broker for AMQP.',
        usage:
          'Connect with $AMQP_URL. The guest user works from localhost only. The management web page is not enabled.',
        memory_bytes: 536870912,
        port: 5672,
        variables: ['AMQP_URL', 'RABBITMQ_URL'],
      },
      [['4', 91, false]],
    ),
    entry(
      {
        name: 'kafka',
        label: 'Kafka',
        group: 'queues',
        description: 'Event streaming, one broker.',
        usage:
          'Connect to $KAFKA_BOOTSTRAP_SERVERS in plain text. One broker: create topics with replication factor 1.',
        memory_bytes: 1073741824,
        port: 9092,
        variables: ['KAFKA_BOOTSTRAP_SERVERS'],
      },
      [['4.1', 236, false]],
    ),
    entry(
      {
        name: 'nats',
        label: 'NATS',
        group: 'queues',
        description: 'Messaging system, with JetStream.',
        usage:
          'Connect with $NATS_URL, without a password. JetStream is on and keeps its streams in memory.',
        memory_bytes: 134217728,
        port: 4222,
        variables: ['NATS_URL'],
      },
      [['2', 12, false]],
    ),
    entry(
      {
        name: 'mailpit',
        label: 'Mailpit',
        group: 'stand-ins',
        description: 'Catches e-mail, and shows it over an API.',
        usage:
          'Send mail to $SMTP_URL without a password: nothing leaves the sandbox. Read what arrived from $MAILPIT_URL/api/v1/messages.',
        memory_bytes: 134217728,
        port: 1025,
        variables: ['MAILPIT_URL', 'SMTP_HOST', 'SMTP_PORT', 'SMTP_URL'],
      },
      [['1.35', 15, false]],
    ),
    entry(
      {
        name: 's3',
        label: 'S3 storage',
        group: 'stand-ins',
        description: 'Object storage with the S3 API, served by SeaweedFS.',
        usage:
          'S3 is on $AWS_ENDPOINT_URL_S3 and accepts the set keys. Use path-style addresses, and create the buckets the project needs first.',
        memory_bytes: 536870912,
        port: 8333,
        variables: [
          'AWS_ACCESS_KEY_ID',
          'AWS_DEFAULT_REGION',
          'AWS_ENDPOINT_URL_S3',
          'AWS_SECRET_ACCESS_KEY',
        ],
      },
      [['4', 301, false]],
    ),
    entry(
      {
        name: 'wiremock',
        label: 'WireMock',
        group: 'stand-ins',
        description: 'Made-up HTTP APIs.',
        usage:
          'Add made-up answers with POST $WIREMOCK_URL/__admin/mappings, then point the code under test at $WIREMOCK_URL.',
        memory_bytes: 536870912,
        port: 8089,
        variables: ['WIREMOCK_URL'],
      },
      [['3', 98, false]],
    ),
    entry(
      {
        name: 'oidc',
        label: 'OpenID Connect provider',
        group: 'stand-ins',
        description: 'A sign-in provider for tests, served by Dex, with a test client and user.',
        usage:
          "Sign in as dev@example.com with the password 'password'. Client dev has $OIDC_CLIENT_SECRET and callbacks on localhost 3000, 5173, 8000, 8080. dev-public takes any localhost callback.",
        memory_bytes: 134217728,
        port: 5556,
        variables: ['OIDC_CLIENT_ID', 'OIDC_CLIENT_SECRET', 'OIDC_ISSUER'],
      },
      [['2.45', 48, false]],
    ),
    entry(
      {
        name: 'postgresql-client',
        label: 'PostgreSQL client',
        group: 'databases',
        kind: 'tool',
        description: 'psql, pg_dump and pg_restore.',
        usage:
          'psql, pg_dump, pg_restore and pg_isready are on the PATH. The server is not part of this tool: choose the PostgreSQL service for one.',
        commands: ['psql', 'pg_dump', 'pg_restore', 'pg_isready'],
      },
      [['18', 0, true]],
    ),
    entry(
      {
        name: 'mysql-client',
        label: 'MySQL client',
        group: 'databases',
        kind: 'tool',
        description: 'mysql, mysqldump and mysqladmin.',
        usage:
          'Connect over TCP with --protocol=TCP -h 127.0.0.1: without it mysql looks for a socket file and fails.',
        commands: ['mysql', 'mysqldump', 'mysqladmin'],
      },
      [['9.7', 0, false]],
    ),
    entry(
      {
        name: 'redis-client',
        label: 'Redis client',
        group: 'databases',
        kind: 'tool',
        description: 'redis-cli.',
        usage: 'redis-cli is on the PATH and connects to localhost:6379 by default.',
        commands: ['redis-cli'],
      },
      [['8', 0, true]],
    ),
    entry(
      {
        name: 'mongosh',
        label: 'MongoDB shell',
        group: 'databases',
        kind: 'tool',
        description: 'mongosh, the shell of MongoDB.',
        usage:
          'Run a script with mongosh "$MONGODB_URL" --quiet --eval. The old mongo command does not exist.',
        commands: ['mongosh'],
      },
      [['2', 0, false]],
    ),
    entry(
      {
        name: 'sqlcmd',
        label: 'sqlcmd',
        group: 'databases',
        kind: 'tool',
        description: 'Command line of SQL Server.',
        usage:
          "sqlcmd -S 127.0.0.1 -C trusts the server's own certificate. Without -C the connection fails. The password is read from SQLCMDPASSWORD.",
        commands: ['sqlcmd'],
      },
      [['1', 0, false]],
    ),
    entry(
      {
        name: 'nats-cli',
        label: 'NATS client',
        group: 'queues',
        kind: 'tool',
        description: 'The nats command for streams and subjects.',
        usage:
          'nats --server nats://127.0.0.1:4222 stream ls lists the streams. Create a stream before a JetStream publish.',
        commands: ['nats'],
      },
      [['0.5', 0, false]],
    ),
    entry(
      {
        name: 'playwright',
        label: 'Playwright folder',
        group: 'browsers',
        kind: 'tool',
        description: 'Points Playwright at the chosen browsers. It comes with each browser.',
        usage:
          'Playwright finds the browsers through PLAYWRIGHT_BROWSERS_PATH. Never run playwright install: downloads are blocked.',
        variables: [
          'PLAYWRIGHT_BROWSERS_PATH',
          'PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD',
          'PLAYWRIGHT_SKIP_VALIDATE_HOST_REQUIREMENTS',
        ],
      },
      [['1', 0, true]],
    ),
    entry(
      {
        name: 'chromium',
        label: 'Chromium',
        group: 'browsers',
        kind: 'tool',
        description: 'Chromium and its headless shell, for Playwright.',
        usage:
          'Chromium 156 stands in for Playwright 1.63 to 1.66: use one of those in the project. Never run playwright install. Outside localhost set proxy to HTTPS_PROXY and ignoreHTTPSErrors.',
        commands: ['chromium'],
        uses: ['playwright'],
      },
      [['156', 0, false]],
    ),
    entry(
      {
        name: 'firefox',
        label: 'Firefox',
        group: 'browsers',
        kind: 'tool',
        description: "Playwright's Firefox.",
        usage:
          "The version is Playwright's: the project needs that exact minor version of playwright. Never run playwright install. In other versions firefox.launch() says the executable is missing.",
        commands: ['firefox'],
        uses: ['playwright'],
      },
      [
        ['1.66', 0, false],
        ['1.65', 0, false],
      ],
    ),
    entry(
      {
        name: 'webkit',
        label: 'WebKit',
        group: 'browsers',
        kind: 'tool',
        description: "Playwright's WebKit.",
        usage:
          "The version is Playwright's: the project needs that exact minor version of playwright. Use webkit.launch(); there is no command. Never run playwright install.",
        uses: ['playwright'],
      },
      [
        ['1.66', 0, false],
        ['1.65', 0, false],
      ],
    ),
    entry(
      {
        name: 'node',
        label: 'Node.js',
        group: 'languages',
        kind: 'tool',
        description: 'Node.js with npm, pnpm, Yarn and Corepack.',
        usage:
          'yarn is 1.x: for a project whose packageManager is Yarn 2 or later, run corepack yarn. A global npm install goes to ~/.npm-global.',
        commands: ['node', 'npm', 'npx', 'corepack', 'pnpm', 'yarn'],
      },
      [
        ['24', 68, true],
        ['22', 71, false],
      ],
    ),
    entry(
      {
        name: 'java',
        label: 'Java',
        group: 'languages',
        kind: 'tool',
        description: 'OpenJDK with Maven and Gradle.',
        usage:
          'java, mvn and gradle already use the proxy and its certificate: set no proxy of your own. Use ./mvnw or ./gradlew when the project has them.',
        variables: ['JAVA_HOME'],
        commands: ['java', 'javac', 'jar', 'jshell', 'mvn', 'gradle'],
      },
      [
        ['21', 420, false],
        ['25', 355, false],
      ],
    ),
    entry(
      {
        name: 'rust',
        label: 'Rust',
        group: 'languages',
        kind: 'tool',
        description: 'rustc and cargo.',
        usage:
          'There is no rustup, clippy or rustfmt: do not try to add a toolchain. A rust-toolchain file that names another version is ignored.',
        commands: ['rustc', 'cargo', 'rustdoc'],
      },
      [['1.100', 0, false]],
    ),
    entry(
      {
        name: 'dotnet',
        label: '.NET',
        group: 'languages',
        kind: 'tool',
        description: 'The .NET SDK.',
        usage:
          'Only the .NET 10 SDK is here: a project for an older framework builds but needs DOTNET_ROLL_FORWARD=Major to run. A global.json that pins another SDK fails.',
        variables: ['DOTNET_CLI_TELEMETRY_OPTOUT', 'DOTNET_NOLOGO', 'DOTNET_ROOT'],
        commands: ['dotnet'],
      },
      [['10', 0, false]],
    ),
    entry(
      {
        name: 'php',
        label: 'PHP',
        group: 'languages',
        kind: 'tool',
        description: 'PHP with Composer.',
        usage:
          'php and composer are on the PATH. pecl and new extensions are not available. php -m lists what is built in.',
        commands: ['php', 'composer'],
      },
      [['8.5', 0, false]],
    ),
    entry(
      {
        name: 'ruby',
        label: 'Ruby',
        group: 'languages',
        kind: 'tool',
        description: 'Ruby with Bundler.',
        usage:
          'Gems install to ~/.gem. For a project run bundle config set --local path vendor/bundle, then bundle install.',
        commands: ['ruby', 'gem', 'bundle', 'bundler', 'rake', 'irb'],
      },
      [['3.4', 0, false]],
    ),
    entry(
      {
        name: 'cpp',
        label: 'C and C++ tools',
        group: 'languages',
        kind: 'tool',
        description: 'Clang, CMake and Ninja.',
        usage:
          "cmake -G Ninja builds fastest. clang uses the headers and the C++ library of the image's GCC. gcc and make are also there.",
        commands: ['clang', 'clang++', 'cmake', 'ctest', 'ninja'],
      },
      [['23', 467, false]],
    ),
    entry(
      {
        name: 'go',
        label: 'Go',
        group: 'languages',
        kind: 'tool',
        description: 'Another Go version than the image has.',
        usage:
          "This go comes before the image's own. It does not download other toolchains: lower the go line of go.mod or ask for another version.",
        variables: ['GOTOOLCHAIN'],
        commands: ['go', 'gofmt'],
      },
      [
        ['1.26', 0, false],
        ['1.25', 0, false],
      ],
    ),
    entry(
      {
        name: 'python',
        label: 'Python',
        group: 'languages',
        kind: 'tool',
        description: 'Another Python version than the image has.',
        usage:
          'This python comes before the image\'s own. Make a venv first: python -m venv .venv. uv needs --python "$(command -v python)" to choose it.',
        commands: ['python', 'python3', 'pip', 'pip3'],
      },
      [
        ['3.12', 0, false],
        ['3.14', 0, false],
      ],
    ),
    entry(
      {
        name: 'semgrep',
        label: 'Semgrep',
        group: 'quality',
        kind: 'tool',
        description: 'Static analysis with rules.',
        usage:
          'Registry rules need semgrep.dev, which is often blocked: write rules in a file and run semgrep scan --config rules.yaml --metrics=off.',
        variables: ['SEMGREP_ENABLE_VERSION_CHECK', 'SEMGREP_SEND_METRICS'],
        commands: ['semgrep'],
      },
      [['1', 0, false]],
    ),
    entry(
      {
        name: 'trivy',
        label: 'Trivy',
        group: 'quality',
        kind: 'tool',
        description: 'Scans for vulnerabilities, secrets and wrong configuration.',
        usage:
          'A vulnerability scan downloads a database first. Without it use trivy fs --scanners secret,misconfig --skip-check-update.',
        commands: ['trivy'],
      },
      [['0.77', 0, false]],
    ),
    entry(
      {
        name: 'gitleaks',
        label: 'Gitleaks',
        group: 'quality',
        kind: 'tool',
        description: 'Finds secrets in a repository.',
        usage:
          'gitleaks dir . scans files and gitleaks git . the history. It exits with 1 when it finds a secret.',
        commands: ['gitleaks'],
      },
      [['8', 0, false]],
    ),
    entry(
      {
        name: 'shellcheck',
        label: 'ShellCheck',
        group: 'quality',
        kind: 'tool',
        description: 'Lints shell scripts.',
        usage: 'shellcheck script.sh reports mistakes of a shell script. -x follows sourced files.',
        commands: ['shellcheck'],
      },
      [['0.11', 0, false]],
    ),
    entry(
      {
        name: 'k6',
        label: 'k6',
        group: 'quality',
        kind: 'tool',
        description: 'Load tests written in JavaScript.',
        usage:
          "k6 run script.js. It is not Node: npm packages do not load. Test only localhost, and keep the load small: it shares the sandbox's CPU.",
        variables: ['K6_NO_USAGE_REPORT'],
        commands: ['k6'],
      },
      [['2', 0, false]],
    ),
    entry(
      {
        name: 'opentofu',
        label: 'OpenTofu',
        group: 'infrastructure',
        kind: 'tool',
        description: 'The open source fork of Terraform.',
        usage:
          'The command is tofu, not terraform. tofu validate needs tofu init -backend=false first, which downloads providers from registry.opentofu.org.',
        commands: ['tofu'],
      },
      [['1.13', 0, false]],
    ),
    entry(
      {
        name: 'awscli',
        label: 'AWS CLI',
        group: 'infrastructure',
        kind: 'tool',
        description: 'The aws command.',
        usage:
          'There is no credential in the sandbox of its own: aws works only through a connection the platform offers. Set AWS_PAGER to an empty value.',
        variables: ['AWS_PAGER'],
        commands: ['aws'],
      },
      [['2', 0, false]],
    ),
    entry(
      {
        name: 'azure-cli',
        label: 'Azure CLI',
        group: 'infrastructure',
        kind: 'tool',
        description: 'The az command.',
        usage:
          'az login needs a person and does not work here: use a connection the platform offers. az extension add downloads into the home folder.',
        variables: ['AZURE_CORE_COLLECT_TELEMETRY'],
        commands: ['az'],
      },
      [['2', 0, false]],
    ),
    entry(
      {
        name: 'google-cloud-sdk',
        label: 'Google Cloud CLI',
        group: 'infrastructure',
        kind: 'tool',
        description: 'gcloud, gsutil and bq.',
        usage:
          'gcloud auth login needs a person and does not work here. gcloud components install is off: only what ships is there.',
        variables: [
          'CLOUDSDK_COMPONENT_MANAGER_DISABLE_UPDATE_CHECK',
          'CLOUDSDK_CORE_DISABLE_USAGE_REPORTING',
        ],
        commands: ['gcloud', 'gsutil', 'bq'],
      },
      [['596', 0, false]],
    ),
    entry(
      {
        name: 'pandoc',
        label: 'Pandoc',
        group: 'documents',
        kind: 'tool',
        description: 'Converts between document formats.',
        usage:
          'pandoc in.md -o out.docx or out.html. There is no LaTeX: for a PDF, write docx or html and convert it with LibreOffice.',
        commands: ['pandoc'],
      },
      [['3', 0, false]],
    ),
    entry(
      {
        name: 'libreoffice',
        label: 'LibreOffice',
        group: 'documents',
        kind: 'tool',
        description: 'Opens and converts office documents.',
        usage:
          'soffice --headless --convert-to pdf --outdir out file.docx. Run one conversion at a time.',
        commands: ['soffice', 'libreoffice'],
      },
      [['26.2', 0, false]],
    ),
    entry(
      {
        name: 'ffmpeg',
        label: 'FFmpeg',
        group: 'documents',
        kind: 'tool',
        description: 'Converts audio and video.',
        usage:
          'ffmpeg and ffprobe are on the PATH. Add -nostdin and -y, or ffmpeg waits for an answer before it overwrites.',
        commands: ['ffmpeg', 'ffprobe'],
      },
      [['8', 0, false]],
    ),
    entry(
      {
        name: 'imagemagick',
        label: 'ImageMagick',
        group: 'documents',
        kind: 'tool',
        description: 'Converts and draws images.',
        usage:
          'Use magick in.png out.jpg. For text name a font file with -font, as no font has a default name.',
        commands: ['magick', 'convert', 'identify', 'mogrify', 'composite', 'montage'],
      },
      [['7', 0, false]],
    ),
    entry(
      {
        name: 'graphviz',
        label: 'Graphviz',
        group: 'documents',
        kind: 'tool',
        description: 'Draws graphs from text.',
        usage: 'dot -Tsvg graph.dot -o graph.svg, or -Tpng.',
        commands: ['dot', 'neato', 'twopi', 'circo', 'fdp', 'sfdp'],
      },
      [['14', 0, false]],
    ),
    // Not in the catalogue: it stands for an entry whose terms an administrator has to accept.
    entry(
      {
        name: 'sqlserver',
        label: 'SQL Server',
        group: 'databases',
        description:
          'SQL database from Microsoft, Developer edition. A made-up entry that shows terms.',
        usage: 'Connect with $MSSQL_URL.',
        memory_bytes: 2147483648,
        port: 1433,
        variables: ['MSSQL_URL'],
        terms: 'https://www.microsoft.com/licensing/terms',
        terms_accepted: false,
        enabled: false,
      },
      [['2025', 620, false]],
    ),
  ],
  templates: [
    {
      name: 'web-app',
      label: 'Web app',
      description: 'Node.js with a browser for Playwright, PostgreSQL and Redis.',
      sandbox_image: 'keelgate-node',
      size: 'large',
      software: [{ name: 'postgresql' }, { name: 'redis' }, { name: 'chromium' }],
    },
    {
      name: 'go-service',
      label: 'Go service',
      description: 'Go with PostgreSQL and Redis.',
      sandbox_image: 'keelgate-go',
      size: 'medium',
      software: [{ name: 'postgresql' }, { name: 'redis' }],
    },
    {
      name: 'python-service',
      label: 'Python service',
      description: 'Python with PostgreSQL and Redis.',
      sandbox_image: 'keelgate-python',
      size: 'medium',
      software: [{ name: 'postgresql' }, { name: 'redis' }],
    },
    {
      name: 'java-service',
      label: 'Java service',
      description: 'Java with Maven, Gradle, PostgreSQL and Redis.',
      sandbox_image: 'keelgate-base',
      size: 'large',
      software: [{ name: 'postgresql' }, { name: 'redis' }, { name: 'java' }],
    },
    {
      name: 'data-work',
      label: 'Data work',
      description: 'Python with PostgreSQL and tools for reports.',
      sandbox_image: 'keelgate-python',
      size: 'large',
      software: [{ name: 'postgresql' }, { name: 'graphviz' }, { name: 'pandoc' }],
    },
    {
      name: 'dotnet-service',
      label: '.NET service',
      description: '.NET with PostgreSQL and Redis.',
      sandbox_image: 'keelgate-base',
      size: 'large',
      software: [{ name: 'postgresql' }, { name: 'redis' }, { name: 'dotnet' }],
    },
    {
      name: 'documents',
      label: 'Documents and media',
      description: 'Converts documents, images and video.',
      sandbox_image: 'keelgate-base',
      size: 'medium',
      software: [
        { name: 'libreoffice' },
        { name: 'pandoc' },
        { name: 'imagemagick' },
        { name: 'ffmpeg' },
        { name: 'graphviz' },
      ],
    },
    {
      name: 'code-review',
      label: 'Code review',
      description: 'Checks a repository for defects, secrets and risky settings.',
      sandbox_image: 'keelgate-base',
      size: 'medium',
      software: [
        { name: 'semgrep' },
        { name: 'trivy' },
        { name: 'gitleaks' },
        { name: 'shellcheck' },
      ],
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
    preset(
      'x-large',
      'X-Large',
      ['8', '16Gi', '40Gi'],
      0,
      'Needs 8 CPUs, and the largest size is 2.',
    ),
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
