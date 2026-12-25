// @vitest-environment node
/**
 * The shell command run for real, with a temporary folder as HOME and an environment built from
 * nothing, so it cannot read or write the settings of whoever runs the tests.
 */
import { spawnSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { buildCommand, type SetupInput } from '.';

// On Windows `bash` on the PATH may be WSL's, so only Git Bash counts.
const BASH =
  process.platform === 'win32'
    ? path.join(process.env.ProgramFiles ?? 'C:\\Program Files', 'Git', 'bin', 'bash.exe')
    : '/bin/bash';
const hasBash = fs.existsSync(BASH);

const input: SetupInput = {
  tool: 'claude-code',
  system: 'posix',
  baseUrl: 'https://api.example.com',
  key: 'keelgate_made-up-key',
  model: 'anthropic/claude-sonnet-4-6',
  productName: 'Acme',
};

let home: string;
beforeEach(() => {
  home = fs.mkdtempSync(path.join(os.tmpdir(), 'cli-setup-'));
});
afterEach(() => fs.rmSync(home, { recursive: true, force: true }));

function run(
  command: string,
  { shell = '/bin/bash', env = {}, args = ['-s'] as string[] } = {},
): { status: number | null; output: string } {
  const result = spawnSync(BASH, ['--noprofile', '--norc', ...args], {
    input: `${command}\n`,
    cwd: home,
    env: {
      PATH: process.env.PATH,
      SystemRoot: process.env.SystemRoot,
      HOME: home,
      HISTFILE: path.join(home, '.history'),
      SHELL: shell,
      ...env,
    } as unknown as NodeJS.ProcessEnv,
    encoding: 'utf8',
    timeout: 60_000,
  });
  return { status: result.status, output: `${result.stdout}${result.stderr}` };
}

const at = (name: string) => path.join(home, name);
const read = (name: string) => fs.readFileSync(at(name), 'utf8');
const write = (name: string, text: string) => {
  fs.mkdirSync(path.dirname(at(name)), { recursive: true });
  fs.writeFileSync(at(name), text);
};
const count = (text: string, part: string) => text.split(part).length - 1;

const HOSTILE = `O'Brien "x" $HOME $(touch pwned) \`touch pwned2\` !y \\n\nCLI_SETUP`;

describe.skipIf(!hasBash)('the shell command', { timeout: 120_000 }, () => {
  it('runs against the temporary home only', () => {
    const { output } = run('printf %s "$HOME"');
    expect(output).toContain(path.basename(home));
  });

  it('adds Claude Code’s settings to the profile and leaves them alone the second time', () => {
    write('.bashrc', 'alias ll="ls -l"\n');
    const command = buildCommand(input);
    const first = run(command);
    expect(first).toMatchObject({ status: 0 });
    const profile = read('.bashrc');
    expect(profile.startsWith('alias ll="ls -l"\n# >>> acme claude-code setup >>>\n')).toBe(true);
    expect(profile).toContain("export ANTHROPIC_BASE_URL='https://api.example.com'\n");
    expect(profile).toContain("export ANTHROPIC_AUTH_TOKEN='keelgate_made-up-key'\n");
    expect(profile).toContain("export CLAUDE_CODE_ENABLE_GATEWAY_MODEL_DISCOVERY='1'\n");
    expect(run(command).status).toBe(0);
    expect(read('.bashrc')).toBe(profile);
  });

  it('replaces its own block with a new key and keeps what stands around it', () => {
    write('.bashrc', 'export A=1\n');
    run(buildCommand(input));
    fs.appendFileSync(at('.bashrc'), 'export B=2\n');
    expect(run(buildCommand({ ...input, key: 'keelgate_second' })).status).toBe(0);
    const profile = read('.bashrc');
    expect(profile.startsWith('export A=1\n')).toBe(true);
    expect(profile.endsWith('setup <<<\nexport B=2\n')).toBe(true);
    expect(profile).toContain('keelgate_second');
    expect(profile).not.toContain('keelgate_made-up-key');
  });

  it('writes the profile of zsh, and says what to add for another shell', () => {
    expect(run(buildCommand(input), { shell: '/usr/bin/zsh' }).status).toBe(0);
    expect(fs.existsSync(at('.zshrc'))).toBe(true);
    const fish = run(buildCommand(input), { shell: '/usr/bin/fish' });
    expect(fish.status).not.toBe(0);
    expect(fish.output).toContain('zsh and bash only');
    expect(fish.output).toContain("export ANTHROPIC_AUTH_TOKEN='keelgate_made-up-key'");
  });

  it.each([
    'export ANTHROPIC_BASE_URL=https://other.example.com\n',
    'ANTHROPIC_AUTH_TOKEN="$OTHER"; export ANTHROPIC_AUTH_TOKEN\n',
    '  export ANTHROPIC_DEFAULT_OPUS_MODEL=x\n',
  ])('changes nothing when the profile holds %j', (setting) => {
    write('.bashrc', setting);
    const result = run(buildCommand(input));
    expect(result.status).not.toBe(0);
    expect(result.output).toContain('Nothing was changed');
    expect(result.output).toContain('Add this yourself:');
    expect(read('.bashrc')).toBe(setting);
  });

  it('is not stopped by a commented setting', () => {
    write('.bashrc', '# export ANTHROPIC_BASE_URL=https://other.example.com\n');
    expect(run(buildCommand(input)).status).toBe(0);
  });

  it('changes nothing when the shell already has another gateway', () => {
    const result = run(buildCommand(input), {
      env: { ANTHROPIC_BASE_URL: 'https://other.example.com' },
    });
    expect(result.status).not.toBe(0);
    expect(fs.existsSync(at('.bashrc'))).toBe(false);
  });

  it.each(['# >>> acme claude-code setup >>>\n', '# <<< acme claude-code setup <<<\n'])(
    'changes nothing when a marker stands alone: %j',
    (marker) => {
      write('.bashrc', `${marker}export KEEP=1\n`);
      const result = run(buildCommand(input));
      expect(result.status).not.toBe(0);
      expect(result.output).toContain('incomplete or repeated');
      expect(read('.bashrc')).toBe(`${marker}export KEEP=1\n`);
    },
  );

  it('keeps hostile values as text', () => {
    const hostile = { ...input, key: HOSTILE, model: HOSTILE, productName: HOSTILE };
    for (const tool of ['claude-code', 'codex', 'opencode', 'evo'] as const) {
      expect(run(buildCommand({ ...hostile, tool }))).toMatchObject({ status: 0 });
    }
    expect(fs.existsSync(at('pwned'))).toBe(false);
    expect(fs.existsSync(at('pwned2'))).toBe(false);
    const oneLine = HOSTILE.replace('\n', ' ');
    // The profile reads back as the value that was given.
    const token = run('. "$HOME/.bashrc"; printf %s "$ANTHROPIC_AUTH_TOKEN"');
    expect(token.output).toBe(oneLine);
    expect(run('. "$HOME/.bashrc"; printf %s "$KEELGATE_CODEX_KEY"').output).toBe(oneLine);
    expect(read('.codex/config.toml')).toContain(`name = ${JSON.stringify(oneLine)}`);
  });

  it('runs under sh -c, under dash and pasted into an interactive bash', () => {
    const command = buildCommand({ ...input, key: 'made!up', productName: 'Hi!! there' });
    const quoted = `'${command.replace(/'/g, `'\\''`)}'`;
    expect(run(`sh -c ${quoted}`)).toMatchObject({ status: 0 });
    const profile = read('.bashrc');
    expect(run(command, { args: ['-i', '-H'] })).toMatchObject({ status: 0 });
    expect(read('.bashrc')).toBe(profile);
    const dash = run('command -v dash').status === 0;
    if (dash) {
      expect(run(command.replace(/^sh </, 'dash <'))).toMatchObject({ status: 0 });
      expect(read('.bashrc')).toBe(profile);
    }
  });

  it.skipIf(process.platform === 'win32')('keeps the key readable by its owner only', () => {
    write('.bashrc', '');
    fs.chmodSync(at('.bashrc'), 0o644);
    run(buildCommand(input));
    expect(fs.statSync(at('.bashrc')).mode & 0o777).toBe(0o600);
  });

  it.skipIf(process.platform === 'win32')('writes through a linked profile', () => {
    write('dotfiles/bashrc', 'export A=1\n');
    fs.symlinkSync(at('dotfiles/bashrc'), at('.bashrc'));
    expect(run(buildCommand(input)).status).toBe(0);
    expect(fs.lstatSync(at('.bashrc')).isSymbolicLink()).toBe(true);
    expect(read('dotfiles/bashrc')).toContain('ANTHROPIC_AUTH_TOKEN');
  });

  describe('Codex', () => {
    const codex = { ...input, tool: 'codex' as const, model: 'openai/gpt-5' };
    const theirs = `approval_policy = "never"
notify = [
  "a",
  ["model"]
]
banner = """
[not a table]
model_provider = "text"
"""

[profiles.fast]
model = "openai/gpt-5-mini"
model_provider = "other"

[model_providers.other]
name = "Other"
`;

    it('puts its keys before the first table and its table at the end', () => {
      write('.codex/config.toml', theirs);
      const command = buildCommand(codex);
      expect(run(command)).toMatchObject({ status: 0 });
      const config = read('.codex/config.toml');
      expect(config).toBe(
        `# >>> acme codex setup >>>
model_provider = "acme"
model = "openai/gpt-5"
# <<< acme codex setup <<<
${theirs}# >>> acme codex provider setup >>>
[model_providers.acme]
name = "Acme"
base_url = "https://api.example.com/v1"
env_key = "KEELGATE_CODEX_KEY"
wire_api = "responses"
# <<< acme codex provider setup <<<
`,
      );
      expect(config).not.toContain(codex.key);
      expect(read('.bashrc')).toContain(`export KEELGATE_CODEX_KEY='keelgate_made-up-key'`);
      expect(run(command).status).toBe(0);
      expect(read('.codex/config.toml')).toBe(config);
    });

    const levels = ['low', 'medium', 'high'] as const;
    const withEffort = { ...codex, efforts: [...levels] };
    const topOf = (config: string) => config.slice(0, config.indexOf('# <<< acme codex setup <<<'));

    it('starts at medium, and writes it once on a second run', () => {
      const command = buildCommand(withEffort);
      expect(run(command)).toMatchObject({ status: 0 });
      const config = read('.codex/config.toml');
      expect(topOf(config)).toContain('model_reasoning_effort = "medium"\n');
      expect(run(command).status).toBe(0);
      expect(read('.codex/config.toml')).toBe(config);
    });

    it.each(['model_reasoning_effort = "high"\n', '"model_reasoning_effort" = "high"\n\n[a]\n'])(
      'leaves a person’s own effort in place of its line: %j',
      (setting) => {
        write('.codex/config.toml', setting);
        const command = buildCommand(withEffort);
        expect(run(command)).toMatchObject({ status: 0 });
        const config = read('.codex/config.toml');
        expect(count(config, 'model_reasoning_effort')).toBe(1);
        expect(config).toContain(setting.split('\n')[0]!);
        expect(run(command).status).toBe(0);
        expect(read('.codex/config.toml')).toBe(config);
      },
    );

    it('drops its own line once the person has added one outside its block', () => {
      run(buildCommand(withEffort));
      const config = read('.codex/config.toml').replace('model_reasoning_effort = "medium"\n', '');
      write(
        '.codex/config.toml',
        config.replace('# <<< acme codex setup <<<\n', '$&model_reasoning_effort = "low"\n'),
      );
      expect(run(buildCommand(withEffort))).toMatchObject({ status: 0 });
      expect(count(read('.codex/config.toml'), 'model_reasoning_effort')).toBe(1);
    });

    it('does not mistake a key inside a table for the person’s effort', () => {
      write('.codex/config.toml', '[profiles.fast]\nmodel_reasoning_effort = "low"\n');
      expect(run(buildCommand(withEffort))).toMatchObject({ status: 0 });
      expect(topOf(read('.codex/config.toml'))).toContain('model_reasoning_effort = "medium"');
    });

    it('does not tell a person who has an effort to add another', () => {
      write('.codex/config.toml', 'model = "x"\nmodel_reasoning_effort = "high"\n');
      const result = run(buildCommand(withEffort));
      expect(result.status).not.toBe(0);
      expect(result.output).toContain('already sets model');
      expect(result.output).not.toContain('model_reasoning_effort = "medium"');
    });

    it('keeps a byte order mark and Windows line endings', () => {
      write('.codex/config.toml', '\uFEFF[a]\r\nb = 1\r\n');
      const command = buildCommand(codex);
      expect(run(command).status).toBe(0);
      const config = read('.codex/config.toml');
      expect(config.startsWith('\uFEFF# >>>')).toBe(true);
      expect(count(config, '\uFEFF')).toBe(1);
      expect(config).toContain('[a]\r\nb = 1\r\n');
      expect(run(command).status).toBe(0);
      expect(read('.codex/config.toml')).toBe(config);
    });

    it.each([
      'model_provider = "other"\n',
      'model = "x"\n[a]\n',
      '"model_provider" = "other"\n',
      'model_providers = { acme = { name = "x" } }\n',
      'model_providers.acme.name = "x"\n',
      '[model_providers.acme]\nname = "x"\n',
      '[ model_providers."acme" ]\n',
      '[model_providers.acme.http_headers]\n',
      '[model_providers]\nacme = { name = "x" }\n',
      'a = """\n"""\nmodel = "x"\n',
    ])('changes nothing when the config holds %j', (setting) => {
      write('.codex/config.toml', setting);
      const result = run(buildCommand(codex));
      expect(result.status).not.toBe(0);
      expect(result.output).toContain('[model_providers.acme]');
      expect(read('.codex/config.toml')).toBe(setting);
      expect(fs.existsSync(at('.bashrc'))).toBe(false);
    });

    it('follows CODEX_HOME', () => {
      expect(run(buildCommand(codex), { env: { CODEX_HOME: `${home}/elsewhere` } }).status).toBe(0);
      expect(read('elsewhere/config.toml')).toContain('model_provider = "acme"');
    });
  });

  describe('OpenCode', () => {
    const openCode = { ...input, tool: 'opencode' as const };

    it('writes its own config, names it in the profile and keeps Claude Code’s block', () => {
      run(buildCommand(input));
      const command = buildCommand(openCode);
      expect(run(command)).toMatchObject({ status: 0 });
      const profile = read('.bashrc');
      expect(profile).toContain('# >>> acme claude-code setup >>>');
      expect(profile).toContain('export OPENCODE_CONFIG="$HOME/.config/acme/opencode.json"');
      expect(JSON.parse(read('.config/acme/opencode.json')).model).toBe(
        'acme/anthropic/claude-sonnet-4-6',
      );
      expect(run(command).status).toBe(0);
      expect(read('.bashrc')).toBe(profile);
    });

    it.each([
      { env: { OPENCODE_CONFIG: '/somewhere/else.json' }, profile: '' },
      { env: {}, profile: 'export OPENCODE_CONFIG=/somewhere/else.json\n' },
    ])('changes nothing when another config is named: %j', ({ env, profile }) => {
      write('.bashrc', profile);
      const result = run(buildCommand(openCode), { env });
      expect(result.status).not.toBe(0);
      expect(result.output).toContain('OPENCODE_CONFIG');
      expect(read('.bashrc')).toBe(profile);
      expect(fs.existsSync(at('.config'))).toBe(false);
    });
  });

  describe('Evo', () => {
    const evo = { ...input, tool: 'evo' as const };
    const config = (name = '.evo/agent/models.json') =>
      JSON.parse(read(name).replace(/^\/\/.*$/gm, ''));

    it('writes its models file and the key, and replaces only its own the second time', () => {
      expect(run(buildCommand(evo))).toMatchObject({ status: 0 });
      expect(config().providers.acme.models).toEqual([{ id: 'anthropic/claude-sonnet-4-6' }]);
      expect(read('.evo/agent/models.json')).not.toContain('keelgate_made-up-key');
      expect(read('.bashrc')).toContain("export KEELGATE_EVO_KEY='keelgate_made-up-key'");
      expect(run(buildCommand({ ...evo, model: 'openai/gpt-5' })).status).toBe(0);
      expect(config().providers.acme.models).toEqual([{ id: 'openai/gpt-5' }]);
    });

    it('changes nothing when the person has a models file', () => {
      write('.evo/agent/models.json', '{ "providers": {} }\n');
      const result = run(buildCommand(evo));
      expect(result.status).not.toBe(0);
      expect(result.output).toContain('already has settings of yours');
      expect(result.output).toContain('"apiKey": "$KEELGATE_EVO_KEY"');
      expect(read('.evo/agent/models.json')).toBe('{ "providers": {} }\n');
      expect(fs.existsSync(at('.bashrc'))).toBe(false);
    });

    it('follows EVO_CODING_AGENT_DIR', () => {
      const env = { EVO_CODING_AGENT_DIR: `${home}/elsewhere` };
      expect(run(buildCommand(evo), { env }).status).toBe(0);
      expect(config('elsewhere/models.json').providers.acme).toBeDefined();
    });
  });
});
