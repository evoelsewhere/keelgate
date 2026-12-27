/**
 * @tier 3 — catalogs-scoped. Sample plugins and one whole skill as skills-service and the BFF return
 * them, for stories and tests.
 */

import type {
  BundlePlugin,
  PluginAcceptance,
  PluginComponent,
  PluginComponentKind,
  PluginConnection,
  PluginCounts,
  PluginDetail,
  PluginDetailComponent,
  PluginSummary,
  PluginUse,
  RunPlugin,
  RunSkills,
  Skill,
  SkillDraft,
  SkillDraftPlugin,
  SkillFile,
  SkillFileEntry,
  SkillFileType,
} from '@keelgate/shared/api';
import { draftSkill, marketplaceDraft } from './source-story-fixtures';

const COMMIT = '3f2a9c1e0b7d4f5a6c8e9d0f1a2b3c4d5e6f7a8b';
const AT = '2026-12-20T09:30:00Z';
const ADMIN = { id: 'u-1', name: 'Dana Admin' };

/** A 1x1 PNG. */
const PNG =
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==';

const HARNESSES = ['claude-code', 'codex', 'evo'] as const;
type State = PluginUse['state'] | [PluginUse['state'], string];

const uses = (claude: State, codex: State = claude, evo: State = codex): PluginUse[] =>
  [claude, codex, evo].map((value, i) => {
    const [state, note] = Array.isArray(value) ? value : [value];
    return { harness: HARNESSES[i]!, state, ...(note && { note }) };
  });

/** The table of the ADR, decision 2. */
function componentUses(part: PluginComponent): PluginUse[] {
  if (part.problem) return uses(['no', part.problem]);
  switch (part.kind) {
    case 'command':
    case 'rule':
      return uses('yes');
    case 'agent':
      return uses('yes', ['yes', 'Tool limits do not apply.'], 'yes');
    case 'hook':
      return part.hook?.type === 'command' && part.hook.format !== 'cursor' && !part.hook.if
        ? uses('accept', ['no', 'Codex does not run plugin hooks here.'], 'accept')
        : uses(['no', 'This kind of hook is not run.']);
    case 'mcp_server':
      return uses(part.server?.transport === 'stdio' ? 'accept' : 'gateway');
    default:
      return uses(['no', 'No harness here uses this part.']);
  }
}

function component(
  kind: PluginComponentKind,
  name: string,
  file: string,
  rest: Partial<PluginComponent> = {},
  acceptance?: Partial<PluginAcceptance>,
): PluginDetailComponent {
  const part: PluginComponent = { id: `${kind}:${name}`, kind, name, file, ...rest };
  const program = kind === 'hook' || part.server?.transport === 'stdio';
  const applies = componentUses(part);
  return {
    ...part,
    uses: applies,
    ...(program &&
      applies.some((u) => u.state === 'accept') && {
        acceptance: { digest: `${kind}-${name}`.padEnd(64, '0'), accepted: false, ...acceptance },
      }),
  };
}

function file(
  path: string,
  size: number,
  type: SkillFileType = 'text',
  rest: Partial<SkillFileEntry> = {},
): SkillFileEntry {
  return { path, size, type, ...rest };
}

const script = (path: string, size: number) =>
  file(path, size, 'text', { script: true, executable: true });

function counts(parts: PluginDetailComponent[], skills: number): PluginCounts {
  const out: PluginCounts = skills ? { skill: skills } : {};
  for (const part of parts) out[part.kind] = (out[part.kind] ?? 0) + 1;
  return out;
}

type PluginInput = Pick<PluginDetail, 'name' | 'title' | 'description' | 'format'> &
  Partial<PluginDetail>;

function plugin(input: PluginInput): PluginDetail {
  const components = input.components ?? [];
  const skills = input.skills ?? [];
  const programs = components.filter((c) => c.acceptance);
  return {
    source: 'official',
    sourceName: 'claude-plugins-official',
    version: '1.2.0',
    repository: 'anthropics/claude-plugins-official',
    folder: `plugins/${input.name}`,
    commit: COMMIT,
    updateAvailable: false,
    counts: counts(components, skills.length),
    programs: {
      total: programs.length,
      accepted: programs.filter((c) => c.acceptance?.accepted).length,
    },
    bundles: [],
    githubWebUrl: 'https://github.com',
    origin: 'external',
    skills,
    skillUses: skills.length ? uses('yes') : [],
    components,
    files: [],
    omitted: [],
    complete: true,
    updatedBy: ADMIN,
    updatedAt: AT,
    ...input,
  };
}

const skillOf = (pluginName: string, name: string, title: string, files: number) => ({
  path: `plugins/${pluginName}/skills/${name}`,
  name,
  title,
  description: `${title} for a pull request.`,
  folder: `skills/${name}`,
  files,
  manualOnly: false,
});

const HOOKS = 'hooks/hooks.json';
const hook = (
  name: string,
  value: NonNullable<PluginComponent['hook']>,
  acceptance?: Partial<PluginAcceptance>,
) => component('hook', name, HOOKS, { hook: value }, acceptance);

/** A Claude Code plugin with every kind of part a harness uses. One hook is accepted, one outdated. */
export const CLAUDE_PLUGIN: PluginDetail = plugin({
  name: 'code-review',
  title: 'Code Review',
  description: 'Review pull requests with commands, agents, hooks and servers.',
  format: 'claude',
  author: { name: 'Anthropic', url: 'https://anthropic.com' },
  license: 'Apache-2.0',
  homepage: 'https://example.com/code-review',
  keywords: ['review', 'git'],
  manifestPath: '.claude-plugin/plugin.json',
  manifest: JSON.stringify({ name: 'code-review', version: '1.2.0' }, null, 2),
  readme: 'README.md',
  bundles: [{ slug: 'code-review', name: 'Code review' }],
  skills: [
    skillOf('code-review', 'review', 'Review', 3),
    skillOf('code-review', 'summarise', 'Summarise', 1),
  ],
  components: [
    component('command', 'review-pr', 'commands/review-pr.md', {
      description: 'Review one pull request.',
      command: { argumentHint: '[pr]', tools: ['Bash'], bodyStart: 80 },
    }),
    component('command', 'changelog', 'commands/changelog.md', {
      description: 'Write the changelog entry.',
      command: { bodyStart: 44 },
    }),
    component('command', 'broken', 'commands/broken.md', {
      problem: 'This command has no description.',
      command: { bodyStart: 0 },
    }),
    component('agent', 'reviewer', 'agents/reviewer.md', {
      description: 'Reads a change and finds bugs.',
      agent: { tools: ['Read', 'Grep'], model: 'sonnet', format: 'claude', bodyStart: 90 },
    }),
    component('agent', 'tester', 'agents/tester.md', {
      description: 'Writes the missing tests.',
      agent: { format: 'claude', bodyStart: 60 },
    }),
    component('rule', 'typescript', 'rules/typescript.md', {
      description: 'How we write TypeScript.',
      rule: { globs: ['**/*.ts'], bodyStart: 40 },
    }),
    hook(
      'PreToolUse-1',
      {
        event: 'PreToolUse',
        matcher: 'Bash',
        type: 'command',
        command: 'sh "${CLAUDE_PLUGIN_ROOT}/hooks/guard.sh"',
        timeoutSecs: 30,
        format: 'claude',
      },
      { accepted: true, acceptedBy: ADMIN, acceptedAt: AT },
    ),
    hook(
      'Stop-1',
      {
        event: 'Stop',
        type: 'command',
        command: 'python3 "${CLAUDE_PLUGIN_ROOT}/scripts/lint.py"',
        format: 'claude',
      },
      { outdated: true, acceptedBy: ADMIN, acceptedAt: AT },
    ),
    hook('beforeShellExecution-1', {
      event: 'beforeShellExecution',
      type: 'command',
      command: './hooks/audit.sh',
      format: 'cursor',
    }),
    hook('PostToolUse-1', { event: 'PostToolUse', type: 'http', format: 'claude' }),
    component('mcp_server', 'local-search', '.mcp.json', {
      server: {
        transport: 'stdio',
        command: 'npx',
        args: ['-y', '@acme/search-mcp'],
        env: [
          { name: 'LOG_LEVEL', value: 'info' },
          { name: 'SEARCH_TOKEN', credential: true },
        ],
        placeholders: ['SEARCH_TOKEN'],
      },
    }),
    component('mcp_server', 'tracker', '.mcp.json', {
      server: {
        transport: 'http',
        url: 'https://mcp.example.com/mcp',
        headers: [{ name: 'Authorization', credential: true, prefix: 'Bearer ' }],
        placeholders: ['TRACKER_TOKEN'],
      },
    }),
    component('lsp_server', 'typescript', '.lsp.json'),
    component('output_style', 'terse', 'output-styles/terse.md'),
    component('workflow', 'release', 'workflows/release.js'),
    component('bin', 'review-cli', 'bin/review-cli'),
    component('channel', 'alerts', '.claude-plugin/plugin.json'),
    component('eval', 'finds-bug', 'evals/finds-bug.yaml'),
    component('mod', 'status-line', 'mods/status-line.ts'),
    component('app', 'board', '.app.json'),
    component('extension', 'editor', 'extensions/editor.json'),
    component('theme', 'midnight', 'themes/midnight.json'),
    component('monitor', 'ci', 'monitors/monitors.json'),
    component('other', 'settings', 'settings.json'),
  ],
  network: ['mcp.example.com', 'api.github.com'],
  dependencies: [
    { name: 'git-helpers', version: '^1.0.0', status: 'present' },
    { name: 'secrets-scan', marketplace: 'acme-tools', status: 'missing' },
  ],
  warnings: ['The manifest names a folder that is not there: prompts.'],
  files: [
    file('.claude-plugin/plugin.json', 180),
    file('.app.json', 60),
    file('.lsp.json', 90),
    file('.mcp.json', 420),
    file('README.md', 900),
    file('agents/reviewer.md', 640),
    file('agents/tester.md', 320),
    file('assets/logo.png', 68, 'image'),
    script('bin/review-cli', 900),
    file('commands/broken.md', 40),
    file('commands/changelog.md', 210),
    file('commands/review-pr.md', 510),
    file('evals/finds-bug.yaml', 260),
    file('extensions/editor.json', 80),
    script('hooks/audit.sh', 120),
    script('hooks/guard.sh', 230),
    file(HOOKS, 700),
    file('mods/status-line.ts', 500),
    file('monitors/monitors.json', 140),
    file('output-styles/terse.md', 180),
    file('rules/typescript.md', 300),
    script('scripts/lint.py', 1_450),
    file('skills/review/SKILL.md', 1_200),
    file('skills/review/references/guide.md', 2_300),
    script('skills/review/scripts/diff.sh', 340),
    file('settings.json', 70),
    file('skills/summarise/SKILL.md', 600),
    file('themes/midnight.json', 220),
    file('workflows/release.js', 1_100),
  ],
});

export const CODEX_PLUGIN: PluginDetail = plugin({
  source: 'openai',
  sourceName: 'openai-plugins',
  repository: 'openai/plugins',
  name: 'figma',
  title: 'Figma',
  description: 'Turn designs into code.',
  format: 'codex',
  version: '0.4.1',
  updateAvailable: true,
  manifestPath: '.codex-plugin/plugin.json',
  manifest: JSON.stringify({ name: 'figma', version: '0.4.1' }, null, 2),
  skills: [skillOf('figma', 'implement-design', 'Implement design', 2)],
  components: [
    component('mcp_server', 'figma', '.mcp.json', {
      server: { transport: 'http', url: 'https://mcp.figma.com/mcp' },
    }),
    component('app', 'figma', '.app.json'),
  ],
  files: [
    file('.app.json', 60),
    file('.codex-plugin/plugin.json', 240),
    file('.mcp.json', 110),
    file('skills/implement-design/SKILL.md', 3_100),
    file('skills/implement-design/assets/frame.png', 68, 'image'),
  ],
  omitted: [{ path: 'assets/demo.mov', reason: 'The file is over 4 MiB.' }],
});

const cursorRule = (name: string, always: boolean) =>
  component('rule', name, `rules/${name}.mdc`, {
    description: `The ${name} rule.`,
    rule: { ...(always ? { always } : { globs: ['**/*.tsx'] }), bodyStart: 50 },
  });

export const CURSOR_PLUGIN: PluginDetail = plugin({
  source: 'cursor',
  sourceName: 'cursor-plugins',
  repository: 'cursor/plugins',
  name: 'frontend-rules',
  title: 'Frontend rules',
  description: 'Rules for React work.',
  format: 'cursor',
  version: '',
  manifestPath: '.cursor-plugin/plugin.json',
  manifest: JSON.stringify({ name: 'frontend-rules' }, null, 2),
  components: [cursorRule('accessibility', true), cursorRule('components', false)],
  files: [
    file('.cursor-plugin/plugin.json', 90),
    file('rules/accessibility.mdc', 800),
    file('rules/components.mdc', 650),
  ],
});

const PERSONAL = { updatedBy: ADMIN, updatedAt: AT };

/** A remote server of OPTIONS_PLUGIN in one connection state. */
function remote(
  name: string,
  state: PluginConnection['state'],
  rest: Partial<PluginDetailComponent> = {},
  connection: Partial<PluginConnection> = {},
): PluginDetailComponent {
  const url = `https://${name}.example.com/mcp`;
  return {
    ...component('mcp_server', name, '.mcp.json', { server: { transport: 'http', url } }),
    connection: { state, digest: name.padEnd(64, '0'), ...connection },
    filled: { url },
    ...rest,
  };
}

const connected = { server: 'linear', connectedBy: ADMIN, connectedAt: AT };

/** Options of every kind, and four remote servers, one in each connection state. */
export const OPTIONS_PLUGIN: PluginDetail = plugin({
  name: 'support-desk',
  title: 'Support desk',
  description: 'Answer tickets with the help of four remote servers.',
  format: 'claude',
  servers: { total: 4, connected: 1, changed: 1 },
  options: [
    {
      key: 'site',
      type: 'string',
      title: 'Site',
      description: 'The address of your help desk.',
      required: true,
      sensitive: false,
      set: false,
      usedBy: ['mcp_server:zendesk'],
    },
    {
      key: 'api_token',
      type: 'string',
      title: 'API token',
      required: true,
      sensitive: true,
      set: false,
      usedBy: ['mcp_server:zendesk'],
    },
    {
      key: 'region',
      type: 'string',
      title: 'Region',
      required: false,
      sensitive: false,
      default: 'eu',
      choices: ['eu', 'us', 'apac'],
      value: 'us',
      set: true,
      usedBy: ['mcp_server:linear'],
      ...PERSONAL,
    },
    {
      key: 'max_tickets',
      type: 'number',
      title: 'Tickets per run',
      required: false,
      sensitive: false,
      default: '20',
      min: 1,
      max: 100,
      set: false,
      usedBy: [],
    },
    {
      key: 'send_replies',
      type: 'boolean',
      title: 'Send replies',
      description: 'Off keeps each reply as a draft.',
      required: false,
      sensitive: false,
      default: 'true',
      set: false,
      usedBy: [],
    },
    {
      key: 'domains',
      type: 'array',
      title: 'Customer domains',
      description: 'Tickets from other domains are left alone.',
      required: false,
      sensitive: false,
      multiple: true,
      value: ['example.com', 'example.org'],
      set: true,
      usedBy: [],
      ...PERSONAL,
    },
  ],
  components: [
    remote('linear', 'connected', { options: ['region'] }, connected),
    remote('slack', 'not_connected'),
    remote(
      'docs',
      'changed',
      {},
      { ...connected, server: 'docs', previous: { url: 'https://old.example.com/mcp' } },
    ),
    remote(
      'zendesk',
      'impossible',
      {
        options: ['site', 'api_token'],
        blocked: 'Needs the option "Site".',
        filled: {
          url: '${user_config.site}/mcp',
          headers: [
            {
              name: 'Authorization',
              credential: true,
              prefix: 'Bearer ',
              option: 'api_token',
              label: 'API token',
            },
          ],
        },
      },
      { reason: 'The address needs the option "Site".' },
    ),
  ],
  files: [file('.mcp.json', 640)],
});

/** Imported before this release: its files and components are unknown. */
export const LEGACY_PLUGIN: PluginDetail = plugin({
  name: 'docs',
  title: 'Docs',
  description: 'Write documents.',
  format: 'claude',
  version: '',
  complete: false,
  skills: [skillOf('docs', 'write', 'Write', 0)],
});

export const PLUGIN_FIXTURES: PluginDetail[] = [
  CLAUDE_PLUGIN,
  CODEX_PLUGIN,
  CURSOR_PLUGIN,
  LEGACY_PLUGIN,
  OPTIONS_PLUGIN,
];

/** The list entry of a plugin, as GET /api/skills/plugins answers. */
export function pluginSummary(detail: PluginDetail): PluginSummary {
  const { source, sourceName, name, title, description, version, format } = detail;
  const { repository, folder, commit, updateAvailable, programs, bundles } = detail;
  return {
    ...{ source, sourceName, name, title, description, version, format },
    ...{ repository, folder, commit, updateAvailable, programs, bundles },
    counts: detail.counts,
    ...(detail.servers && { servers: detail.servers }),
  };
}

export const PLUGIN_SUMMARIES: PluginSummary[] = PLUGIN_FIXTURES.map(pluginSummary).sort((a, b) =>
  a.name.localeCompare(b.name),
);

/** A file as the file routes answer it, from its listing and, for text, its content. */
function body(entry: SkillFileEntry, content?: string): SkillFile {
  const base = { path: entry.path, type: entry.type, size: entry.size };
  if (entry.size > 1024 * 1024) return { ...base, content: '', tooLarge: true };
  if (entry.type === 'image') {
    return { ...base, content: PNG, encoding: 'base64', mediaType: 'image/png' };
  }
  if (entry.type === 'binary') return { ...base, content: '' };
  return { ...base, content: content ?? `Contents of ${entry.path}.\n` };
}

const PLUGIN_TEXTS: Record<string, string> = {
  'README.md': '# Code Review\n\nReview pull requests.\n\n## Commands\n\n`/review-pr 12`\n',
  'commands/review-pr.md':
    '---\ndescription: Review one pull request.\nargument-hint: "[pr]"\n---\nReview pull request $ARGUMENTS.\n',
  'hooks/guard.sh': '#!/bin/sh\nread -r input\ncase "$input" in *"rm -rf"*) exit 2 ;; esac\n',
  'scripts/lint.py':
    '#!/usr/bin/env python3\nimport subprocess\n\nsubprocess.run(["ruff", "check"])\n',
};

/** One file of a plugin of PLUGIN_FIXTURES. */
export function pluginFile(path: string, detail: PluginDetail = CLAUDE_PLUGIN): SkillFile {
  const entry = detail.files.find((f) => f.path === path) ?? file(path, 0);
  return body(entry, PLUGIN_TEXTS[path]);
}

const NESTED_SKILL_MD = `---
name: canvas-design
description: Make posters and other still designs.
license: Apache-2.0
metadata:
  owner: design
allowed-tools: Read, Bash
---

# Canvas design

Read [the guide](references/guide.md), then run \`scripts/render.py\`.
The palette is in \`references/palettes/brand.md\`.

## Output

See [the old checklist](references/checklist.md).
`;

/** Every file of the skill below SKILL.md: folders, scripts, an image, a font and a large schema. */
const NESTED_FILES: SkillFileEntry[] = [
  file('assets/examples/poster.png', 68, 'image'),
  file('canvas-fonts/Lora-Regular.ttf', 133_000, 'binary'),
  file('references/guide.md', 2_400),
  file('references/palettes/brand.md', 380),
  file('references/schema.xsd', 1_600_000),
  script('scripts/lib/colors.py', 720),
  script('scripts/render.py', 4_100),
];

/** A whole skill: nested folders, a missing reference and a file that was left out. */
export const NESTED_SKILL: Skill = {
  marketplace: 'anthropic-skills',
  path: 'skills/canvas-design',
  name: 'canvas-design',
  title: 'Canvas design',
  description: 'Make posters and other still designs.',
  origin: 'external',
  repository: 'anthropics/skills',
  githubWebUrl: 'https://github.com',
  ref: 'main',
  commit: COMMIT,
  version: null,
  tags: [],
  tools: ['Read', 'Bash'],
  manualOnly: false,
  content: NESTED_SKILL_MD,
  files: NESTED_FILES,
  frontmatter: [
    { key: 'name', value: 'canvas-design' },
    { key: 'description', value: 'Make posters and other still designs.' },
    { key: 'license', value: 'Apache-2.0' },
    { key: 'metadata', value: '{"owner":"design"}' },
    { key: 'allowed-tools', value: 'Read, Bash' },
  ],
  references: [
    { path: 'references/guide.md', from: 'SKILL.md', line: 12, status: 'ok' },
    { path: 'scripts/render.py', from: 'SKILL.md', line: 12, status: 'ok' },
    { path: 'references/palettes/brand.md', from: 'SKILL.md', line: 13, status: 'ok' },
    { path: 'references/checklist.md', from: 'SKILL.md', line: 17, status: 'missing' },
  ],
  plugins: [{ source: 'official', name: 'code-review' }],
  omitted: [{ path: 'assets/demo.mov', reason: 'The file is over 4 MiB.' }],
};

const NESTED_TEXTS: Record<string, string> = {
  'references/guide.md': '# Guide\n\n## Layout\n\nLeave wide margins.\n',
  'scripts/render.py': '#!/usr/bin/env python3\nfrom lib.colors import BRAND\n\nprint(BRAND)\n',
  'scripts/lib/colors.py': 'BRAND = (0, 112, 243)\n',
};

/** One file of NESTED_SKILL. */
export function nestedSkillFile(path: string): SkillFile {
  const entry = NESTED_FILES.find((f) => f.path === path) ?? file(path, 0);
  return body(entry, NESTED_TEXTS[path]);
}

/** CLAUDE_PLUGIN as a bundle holds it. */
export const BUNDLE_PLUGIN: BundlePlugin = {
  source: CLAUDE_PLUGIN.source,
  name: CLAUDE_PLUGIN.name,
  title: CLAUDE_PLUGIN.title,
  version: CLAUDE_PLUGIN.version,
  commit: COMMIT,
  counts: CLAUDE_PLUGIN.counts,
  programs: CLAUDE_PLUGIN.programs,
  skills: [],
  uses: {
    'claude-code': ['2 hooks', '1 language server'],
    codex: ['4 hooks'],
    evo: ['2 hooks', '1 language server'],
  },
  servers: [{ name: 'tracker', state: 'not_connected' }],
  toAccept: { 'claude-code': 2, codex: 1, evo: 2 },
  missing: false,
};

type RunStatus = RunPlugin['parts'][number]['status'];

function runParts(detail: PluginDetail): RunPlugin['parts'] {
  return detail.components.map(({ id, kind, name, file: from, uses: applies, ...part }) => {
    const { state, note } = applies[0]!;
    let status: RunStatus = 'delivered';
    if (part.blocked) status = 'blocked';
    else if (state === 'no') status = 'unused';
    else if (state === 'gateway') status = 'gateway';
    else if (state === 'accept' && !part.acceptance?.accepted) status = 'not_accepted';
    const why = part.blocked ?? note;
    return { id, kind, name, status, file: from, ...(why && { note: why }) };
  });
}

const runPlugin = (detail: PluginDetail): RunPlugin => ({
  source: detail.source,
  name: detail.name,
  title: detail.title,
  version: detail.version,
  commit: COMMIT,
  bundles: ['code-review'],
  parts: runParts(detail),
});

/** CLAUDE_PLUGIN in the record of a Claude Code run. */
export const RUN_PLUGIN: RunPlugin = runPlugin(CLAUDE_PLUGIN);

/** A part of a repository as skills-service records it: a text, or a file that is named and not used. */
const repositoryPart = (
  kind: PluginComponentKind,
  name: string,
  note?: string,
): RunPlugin['parts'][number] => ({
  id: `${kind}:${name}`,
  kind,
  name,
  status: note ? 'unused' : 'delivered',
  file: name,
  ...(note && { note }),
});

const NOT_READ_AGAIN =
  'The harness reads it from the repository itself, so it is not delivered again.';

/** A plugin the run's repository brought. Its hooks, servers and settings are never used. */
export const REPOSITORY_PLUGIN: RunPlugin = {
  source: 'repository',
  name: 'team-tools',
  origin: 'repository',
  repository: 'acme/web',
  commit: COMMIT,
  bundles: [],
  parts: [
    repositoryPart('command', 'deploy'),
    repositoryPart('agent', 'reviewer'),
    repositoryPart(
      'hook',
      '.claude/settings.json',
      'Hooks of a repository do not run, and its settings are not used.',
    ),
    repositoryPart(
      'mcp_server',
      '.mcp.json',
      'MCP servers of a repository are not started. Add them in the tool gateway.',
    ),
    repositoryPart('other', 'AGENTS.md', NOT_READ_AGAIN),
    repositoryPart('other', 'CLAUDE.md', NOT_READ_AGAIN),
  ],
};

/** A run with two plugins from the catalog and one from its repository. */
export const RUN_SKILLS: RunSkills = {
  bundles: [{ slug: 'code-review', name: 'Code review', skills: [] }],
  skills: [],
  plugins: [RUN_PLUGIN, runPlugin(OPTIONS_PLUGIN), REPOSITORY_PLUGIN],
};

const unaccepted = (part: PluginDetailComponent): PluginDetailComponent =>
  part.acceptance
    ? { ...part, acceptance: { digest: part.acceptance.digest, accepted: false } }
    : part;

/** CLAUDE_PLUGIN as a preview reads it before the first import. */
export const DRAFT_PLUGIN: SkillDraftPlugin = {
  name: CLAUDE_PLUGIN.name,
  title: CLAUDE_PLUGIN.title,
  description: CLAUDE_PLUGIN.description,
  version: CLAUDE_PLUGIN.version,
  plugin: true,
  repository: CLAUDE_PLUGIN.repository,
  commit: COMMIT,
  read: true,
  leftOut: [],
  warnings: CLAUDE_PLUGIN.warnings ?? [],
  readme: 'README.md',
  network: CLAUDE_PLUGIN.network,
  files: CLAUDE_PLUGIN.files,
  omitted: [{ path: 'assets/demo.mov', reason: 'The file is over 4 MiB.' }],
  options: OPTIONS_PLUGIN.options,
  components: CLAUDE_PLUGIN.components.map(unaccepted),
  skills: ['review', 'summarise'].map((name) =>
    draftSkill({
      path: `plugins/code-review/skills/${name}`,
      name,
      title: name === 'review' ? 'Review' : 'Summarise',
      folder: `skills/${name}`,
    }),
  ),
};

export const pluginDraft = (): SkillDraft =>
  marketplaceDraft({
    id: 'draft-plugin',
    plugins: [DRAFT_PLUGIN, marketplaceDraft().plugins[2]!, marketplaceDraft().plugins[3]!],
  });

/** A newer version of CLAUDE_PLUGIN: a changed command and hook script, a new server address. */
export const UPDATED_PLUGIN: SkillDraftPlugin = {
  ...DRAFT_PLUGIN,
  version: '1.3.0',
  status: 'changed',
  warnings: [],
  omitted: [],
  components: DRAFT_PLUGIN.components!.filter((c) => c.id !== 'rule:typescript').map((c) =>
    c.id === 'mcp_server:tracker'
      ? { ...c, server: { ...c.server!, url: 'https://mcp.tracker.example.com/v2' } }
      : c,
  ),
  changes: [
    {
      path: 'commands/review-pr.md',
      status: 'changed',
      before: 'Review pull request $ARGUMENTS.\n',
      after: 'Review pull request $ARGUMENTS.\nSay what you did not check.\n',
    },
    {
      path: 'hooks/guard.sh',
      status: 'changed',
      before: '#!/bin/sh\nexit 0\n',
      after: '#!/bin/sh\nexit 0\n',
      modeChanged: true,
    },
    { path: 'assets/logo.png', status: 'changed', binary: true },
    { path: 'rules/typescript.md', status: 'removed', before: 'Use strict types.\n' },
  ],
  skills: [
    draftSkill({
      path: 'plugins/code-review/skills/review',
      name: 'review',
      title: 'Review',
      status: 'changed',
      changes: [
        {
          path: 'SKILL.md',
          status: 'changed',
          before: '# Review\n',
          after: '# Review\n\nRead the diff.\n',
        },
      ],
    }),
    draftSkill({
      path: 'plugins/code-review/skills/summarise',
      name: 'summarise',
      title: 'Summarise',
      status: 'unchanged',
    }),
  ],
};

export const pluginUpdateDraft = (): SkillDraft => ({
  ...marketplaceDraft(),
  id: 'draft-plugin-update',
  update: true,
  source: {
    ...marketplaceDraft().source,
    slug: 'official',
    name: 'claude-plugins-official',
    exists: true,
  },
  plugins: [UPDATED_PLUGIN],
});
