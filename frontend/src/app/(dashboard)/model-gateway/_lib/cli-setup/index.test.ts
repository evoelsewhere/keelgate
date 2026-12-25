import { describe, expect, it } from 'vitest';
import { buildCommand, type SetupInput } from '.';
import { setupPlan, openCodeConfig, codexConfig, evoConfig } from './plan';
import { shellQuote } from './posix';
import { powershellQuote } from './windows';

const input: SetupInput = {
  tool: 'claude-code',
  system: 'posix',
  baseUrl: 'https://api.example.com/',
  key: 'keelgate_made-up-key',
  model: 'anthropic/claude-sonnet-4-6',
  productName: 'Acme Control',
};

const TOOLS = ['claude-code', 'codex', 'opencode', 'evo'] as const;

describe('the effort of the chosen model', () => {
  const efforts = ['low', 'medium', 'high', 'max'] as const;
  const plan = (over: Partial<SetupInput> = {}) =>
    setupPlan({ ...input, efforts: [...efforts], ...over });

  it('lets Claude Code offer it without fixing a level', () => {
    for (const system of ['posix', 'windows'] as const) {
      const command = buildCommand({ ...input, system, efforts: [...efforts] });
      expect(command).toContain('CLAUDE_CODE_ALWAYS_ENABLE_EFFORT');
      expect(command).not.toContain('CLAUDE_CODE_EFFORT_LEVEL');
      expect(buildCommand({ ...input, system })).not.toContain('EFFORT');
    }
  });

  it('starts Codex at medium only for a model that takes it', () => {
    expect(codexConfig(plan()).top).toContain('model_reasoning_effort = "medium"');
    for (const levels of [[], ['high' as const]]) {
      expect(codexConfig(plan({ efforts: levels })).top.join()).not.toContain('effort');
    }
  });

  it('gives OpenCode one variant for each level', () => {
    const models = (over?: Partial<SetupInput>) =>
      JSON.parse(openCodeConfig(plan(over)).join('\n')).provider['acme-control'].models;
    expect(models()[input.model]).toEqual({
      variants: {
        low: { reasoningEffort: 'low' },
        medium: { reasoningEffort: 'medium' },
        high: { reasoningEffort: 'high' },
        max: { reasoningEffort: 'max' },
      },
    });
    expect(models({ efforts: [] })[input.model]).toEqual({});
  });
});

describe('evoConfig', () => {
  const provider = (over: Partial<SetupInput> = {}) =>
    JSON.parse(evoConfig(setupPlan({ ...input, tool: 'evo', ...over })).lines.join('\n')).providers[
      'acme-control'
    ];

  it('reads the key from the environment and ends the address in /v1', () => {
    expect(provider()).toEqual({
      name: 'Acme Control',
      baseUrl: 'https://api.example.com/v1',
      api: 'openai-completions',
      apiKey: '$KEELGATE_EVO_KEY',
      models: [{ id: input.model }],
    });
  });

  it('offers exactly the levels the model takes', () => {
    expect(provider({ efforts: ['low', 'max'] }).models[0]).toMatchObject({
      reasoning: true,
      thinkingLevelMap: {
        minimal: null,
        low: 'low',
        medium: null,
        high: null,
        xhigh: null,
        max: 'max',
      },
    });
  });

  it('says which model to start with', () => {
    for (const system of ['posix', 'windows'] as const) {
      expect(buildCommand({ ...input, tool: 'evo', system })).toContain(
        'then start Evo: evo --model acme-control/anthropic/claude-sonnet-4-6',
      );
    }
  });
});

describe('buildCommand', () => {
  it.each(TOOLS)('marks what it writes for %s with the product slug', (tool) => {
    for (const system of ['posix', 'windows'] as const) {
      const command = buildCommand({ ...input, tool, system });
      expect(command).toContain('keelgate_made-up-key');
      if (system === 'posix' || tool === 'codex') {
        expect(command).toMatch(/# >>> acme-control [a-z -]+ setup >>>/);
        expect(command).toMatch(/# <<< acme-control [a-z -]+ setup <<</);
      }
    }
  });

  it.each(TOOLS)('keeps history expansion and tabs out of the shell command of %s', (tool) => {
    const command = buildCommand({ ...input, tool, productName: 'Wow! Inc', key: 'a!b' });
    expect(command).not.toContain('!');
    expect(command).not.toContain('\t');
    expect(command.startsWith("sh <<'CLI_SETUP'\n")).toBe(true);
    expect(command.endsWith('\nCLI_SETUP')).toBe(true);
  });

  it.each(TOOLS)('writes one PowerShell block with no blank line for %s', (tool) => {
    const command = buildCommand({ ...input, tool, system: 'windows' });
    expect(command.startsWith('& {\n')).toBe(true);
    expect(command.endsWith('\n}')).toBe(true);
    expect(command).not.toMatch(/\n\s*\n/);
  });

  it('sets the user variables of Windows unless a test gives another target', () => {
    expect(buildCommand({ ...input, system: 'windows' })).toContain(
      "[Environment]::SetEnvironmentVariable($name, $value, 'User')",
    );
    const command = buildCommand(
      { ...input, system: 'windows' },
      { userEnvironment: { read: '{ }', write: '{ }' } },
    );
    expect(command).not.toContain('SetEnvironmentVariable');
    expect(command).not.toContain("'User'");
  });

  it('cannot be broken out of by a line break in a value', () => {
    const command = buildCommand({
      ...input,
      tool: 'codex',
      productName: 'A\nCLI_SETUP\nrm -rf x',
    });
    expect(command.split('\n').filter((line) => line === 'CLI_SETUP')).toHaveLength(1);
  });
});

describe('the settings', () => {
  it('drops a trailing slash of the address and ends the OpenAI ones in /v1', () => {
    const plan = setupPlan(input);
    expect(plan.baseUrl).toBe('https://api.example.com');
    expect(codexConfig(plan).table).toContain('base_url = "https://api.example.com/v1"');
    expect(openCodeConfig(plan).join('\n')).toContain('"baseURL": "https://api.example.com/v1"');
  });

  it('falls back to a fixed key for a name with no ASCII letters', () => {
    expect(setupPlan({ ...input, productName: '東京' }).slug).toBe('provider');
  });

  it('gives OpenCode a config that reads back, with no substitution in the name', () => {
    const name = 'A "quoted" {env:HOME} $x';
    const text = openCodeConfig(setupPlan({ ...input, productName: name })).join('\n');
    const config = JSON.parse(text);
    const [provider] = Object.values(config.provider) as { name: string }[];
    expect(provider!.name).toBe(name);
    expect(text.match(/\{env:/g)).toHaveLength(1);
  });

  it('quotes for each shell', () => {
    expect(shellQuote("it's $x")).toBe(`'it'\\''s $x'`);
    expect(powershellQuote("it's ‘x’")).toBe("'it''s ‘‘x’’'");
  });
});
