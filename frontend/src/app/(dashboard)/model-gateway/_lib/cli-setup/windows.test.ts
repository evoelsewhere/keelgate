// @vitest-environment node
/**
 * The PowerShell command run for real. Its user environment is a folder of files, its profile a
 * temporary one and its process environment built from nothing, so it cannot read or write the
 * settings of whoever runs the tests.
 */
import { spawnSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { buildCommand, type SetupInput, type UserEnvironment } from '.';

const POWERSHELL = path.join(
  process.env.SystemRoot ?? 'C:\\Windows',
  'System32\\WindowsPowerShell\\v1.0\\powershell.exe',
);
const hasPowerShell = process.platform === 'win32' && fs.existsSync(POWERSHELL);

const FILE_ENVIRONMENT: UserEnvironment = {
  read: `{ param($name) $f = Join-Path $env:FAKE_USER_ENV $name; if (Test-Path -LiteralPath $f) { [IO.File]::ReadAllText($f) } }`,
  write: `{ param($name, $value) [IO.File]::WriteAllText((Join-Path $env:FAKE_USER_ENV $name), $value) }`,
};

const input: SetupInput = {
  tool: 'claude-code',
  system: 'windows',
  baseUrl: 'https://api.example.com',
  key: 'keelgate_made-up-key',
  model: 'anthropic/claude-sonnet-4-6',
  productName: 'Acme',
};

let home: string;
beforeEach(() => {
  home = fs.mkdtempSync(path.join(os.tmpdir(), 'cli-setup-'));
  fs.mkdirSync(path.join(home, 'user-env'));
});
afterEach(() => fs.rmSync(home, { recursive: true, force: true }));

const command = (over: Partial<SetupInput> = {}) =>
  buildCommand({ ...input, ...over }, { userEnvironment: FILE_ENVIRONMENT });

function run(script: string, { env = {}, paste = false } = {}) {
  // No test may reach the real user environment, however it built the script.
  if (/SetEnvironmentVariable|'User'/.test(script)) throw new Error('script targets the real user');
  const args = paste
    ? ['-Command', '-']
    : ['-EncodedCommand', Buffer.from(script, 'utf16le').toString('base64')];
  const result = spawnSync(POWERSHELL, ['-NoProfile', '-NonInteractive', ...args], {
    input: paste ? `${script}\n\n` : '',
    cwd: home,
    env: {
      SystemRoot: process.env.SystemRoot,
      windir: process.env.SystemRoot,
      TEMP: home,
      TMP: home,
      USERPROFILE: home,
      HOME: home,
      HOMEDRIVE: home.slice(0, 2),
      HOMEPATH: home.slice(2),
      APPDATA: path.join(home, 'AppData', 'Roaming'),
      LOCALAPPDATA: path.join(home, 'AppData', 'Local'),
      FAKE_USER_ENV: path.join(home, 'user-env'),
      ...env,
    } as unknown as NodeJS.ProcessEnv,
    encoding: 'utf8',
    timeout: 90_000,
  });
  return { status: result.status, output: `${result.stdout}${result.stderr}` };
}

const at = (name: string) => path.join(home, name);
const read = (name: string) => fs.readFileSync(at(name), 'utf8');
const write = (name: string, text: string) => {
  fs.mkdirSync(path.dirname(at(name)), { recursive: true });
  fs.writeFileSync(at(name), text);
};
const userEnv = () =>
  Object.fromEntries(
    fs.readdirSync(at('user-env')).map((name) => [name, read(`user-env/${name}`)]),
  );

const HOSTILE = `O'Brien ‘x’ "y" $env:TEMP $(New-Item pwned) \`n @( ) }\nCLI`;

describe.skipIf(!hasPowerShell)('the PowerShell command', { timeout: 120_000 }, () => {
  it('sets Claude Code’s user variables, and the same ones the second time', () => {
    expect(run(command())).toMatchObject({ status: 0 });
    const set = userEnv();
    expect(set).toEqual({
      ANTHROPIC_BASE_URL: 'https://api.example.com',
      ANTHROPIC_AUTH_TOKEN: 'keelgate_made-up-key',
      ANTHROPIC_DEFAULT_SONNET_MODEL: 'anthropic/claude-sonnet-4-6',
      ANTHROPIC_DEFAULT_HAIKU_MODEL: 'anthropic/claude-sonnet-4-6',
      ANTHROPIC_DEFAULT_OPUS_MODEL: 'anthropic/claude-sonnet-4-6',
      CLAUDE_CODE_ENABLE_GATEWAY_MODEL_DISCOVERY: '1',
    });
    expect(run(command()).status).toBe(0);
    expect(userEnv()).toEqual(set);
    // The address is ours, so a new key replaces the old one.
    run(command({ key: 'keelgate_second' }));
    expect(userEnv().ANTHROPIC_AUTH_TOKEN).toBe('keelgate_second');
  });

  it.each([
    ['ANTHROPIC_BASE_URL', 'https://other.example.com'],
    ['ANTHROPIC_AUTH_TOKEN', 'theirs'],
  ])('changes nothing when %s is already there', (name, value) => {
    write(`user-env/${name}`, value);
    const result = run(command());
    expect(result.output).toContain('Nothing was changed');
    expect(result.output).toContain('ANTHROPIC_AUTH_TOKEN=keelgate_made-up-key');
    expect(userEnv()).toEqual({ [name]: value });
  });

  it('counts a variable of the machine or the shell as already there', () => {
    const result = run(command(), { env: { ANTHROPIC_BASE_URL: 'https://other.example.com' } });
    expect(result.output).toContain('Nothing was changed');
    expect(userEnv()).toEqual({});
  });

  it('runs pasted line by line', () => {
    expect(run(command({ tool: 'codex' }), { paste: true })).toMatchObject({ status: 0 });
    expect(read('.codex/config.toml')).toContain('[model_providers.acme]');
  });

  it('keeps hostile values as text', () => {
    const over = { key: HOSTILE, model: HOSTILE, productName: HOSTILE };
    for (const tool of ['claude-code', 'codex', 'opencode', 'evo'] as const) {
      expect(run(command({ ...over, tool }))).toMatchObject({ status: 0 });
    }
    expect(fs.existsSync(at('pwned'))).toBe(false);
    const oneLine = HOSTILE.replace('\n', ' ');
    expect(userEnv().ANTHROPIC_AUTH_TOKEN).toBe(oneLine);
    expect(userEnv().KEELGATE_CODEX_KEY).toBe(oneLine);
    expect(read('.codex/config.toml')).toContain(`name = ${JSON.stringify(oneLine)}`);
  });

  describe('Codex', () => {
    const codex = () => command({ tool: 'codex', model: 'openai/gpt-5' });
    const theirs = `notify = [\r\n  "a",\r\n  ["model"]\r\n]\r\nbanner = """\r\nmodel = "text"\r\n"""\r\n\r\n[profiles.fast]\r\nmodel = "m"\r\n`;

    it('puts its keys before the first table and keeps the rest byte for byte', () => {
      write('.codex/config.toml', `\uFEFF${theirs}`);
      expect(run(codex())).toMatchObject({ status: 0 });
      const config = read('.codex/config.toml');
      expect(config).toBe(
        `\uFEFF# >>> acme codex setup >>>\r\nmodel_provider = "acme"\r\nmodel = "openai/gpt-5"\r\n# <<< acme codex setup <<<\r\n${theirs}# >>> acme codex provider setup >>>\r\n[model_providers.acme]\r\nname = "Acme"\r\nbase_url = "https://api.example.com/v1"\r\nenv_key = "KEELGATE_CODEX_KEY"\r\nwire_api = "responses"\r\n# <<< acme codex provider setup <<<\r\n`,
      );
      expect(userEnv()).toEqual({ KEELGATE_CODEX_KEY: 'keelgate_made-up-key' });
      expect(run(codex()).status).toBe(0);
      expect(read('.codex/config.toml')).toBe(config);
    });

    it.each([
      'model_provider = "other"\n',
      'model_providers.acme.name = "x"\n',
      '[ model_providers."acme" ]\n',
      '[model_providers]\nacme = { name = "x" }\n',
      '# >>> acme codex setup >>>\nmodel = "x"\n',
    ])('changes nothing when the config holds %j', (setting) => {
      write('.codex/config.toml', setting);
      const result = run(codex());
      expect(result.output).toContain('Nothing was changed');
      expect(read('.codex/config.toml')).toBe(setting);
      expect(userEnv()).toEqual({});
    });

    const withEffort = () => command({ tool: 'codex', efforts: ['low', 'medium', 'high'] });
    const count = (text: string, part: string) => text.split(part).length - 1;

    it('starts at medium, and writes it once on a second run', () => {
      expect(run(withEffort())).toMatchObject({ status: 0 });
      const config = read('.codex/config.toml');
      expect(count(config, 'model_reasoning_effort = "medium"')).toBe(1);
      expect(run(withEffort()).status).toBe(0);
      expect(read('.codex/config.toml')).toBe(config);
    });

    it('leaves a person’s own effort in place of its line', () => {
      write('.codex/config.toml', 'model_reasoning_effort = "high"\r\n');
      expect(run(withEffort())).toMatchObject({ status: 0 });
      const config = read('.codex/config.toml');
      expect(count(config, 'model_reasoning_effort')).toBe(1);
      expect(config).toContain('model_reasoning_effort = "high"');
      expect(run(withEffort()).status).toBe(0);
      expect(read('.codex/config.toml')).toBe(config);
    });

    it('does not tell a person who has an effort to add another', () => {
      write('.codex/config.toml', 'model = "x"\r\nmodel_reasoning_effort = "high"\r\n');
      const result = run(withEffort());
      expect(result.output).toContain('Nothing was changed');
      expect(result.output).not.toContain('model_reasoning_effort = "medium"');
    });

    it('leaves a config that is not UTF-8 alone', () => {
      const bytes = Buffer.from([0x23, 0x20, 0xe9, 0x0a]);
      fs.mkdirSync(at('.codex'));
      fs.writeFileSync(at('.codex/config.toml'), bytes);
      expect(run(codex()).status).not.toBe(0);
      expect(fs.readFileSync(at('.codex/config.toml'))).toEqual(bytes);
      expect(userEnv()).toEqual({});
    });
  });

  describe('OpenCode', () => {
    const openCode = () => command({ tool: 'opencode' });

    it('writes its own config and names it, the same the second time', () => {
      expect(run(openCode())).toMatchObject({ status: 0 });
      const config = read('.config/acme/opencode.json');
      expect(JSON.parse(config).model).toBe('acme/anthropic/claude-sonnet-4-6');
      expect(userEnv()).toEqual({
        OPENCODE_CONFIG: path.join(home, '.config', 'acme', 'opencode.json'),
        KEELGATE_OPENCODE_KEY: 'keelgate_made-up-key',
      });
      expect(run(openCode()).status).toBe(0);
      expect(read('.config/acme/opencode.json')).toBe(config);
    });

    it('changes nothing when another config is named', () => {
      write('user-env/OPENCODE_CONFIG', 'C:\\else.json');
      expect(run(openCode()).output).toContain('Nothing was changed');
      expect(fs.existsSync(at('.config'))).toBe(false);
      expect(userEnv()).toEqual({ OPENCODE_CONFIG: 'C:\\else.json' });
    });
  });

  describe('Evo', () => {
    const evo = (over: Partial<SetupInput> = {}) => command({ tool: 'evo', ...over });
    const config = () =>
      JSON.parse(read('.evo/agent/models.json').replace(/^\/\/.*$/gm, '')).providers.acme;

    it('writes its models file and the key, and replaces only its own the second time', () => {
      expect(run(evo())).toMatchObject({ status: 0 });
      expect(config().models).toEqual([{ id: 'anthropic/claude-sonnet-4-6' }]);
      expect(userEnv()).toEqual({ KEELGATE_EVO_KEY: 'keelgate_made-up-key' });
      expect(run(evo({ model: 'openai/gpt-5' })).status).toBe(0);
      expect(config().models).toEqual([{ id: 'openai/gpt-5' }]);
    });

    it('changes nothing when the person has a models file', () => {
      write('.evo/agent/models.json', '{ "providers": {} }\n');
      expect(run(evo()).output).toContain('already has settings of yours');
      expect(read('.evo/agent/models.json')).toBe('{ "providers": {} }\n');
      expect(userEnv()).toEqual({});
    });
  });
});
