// What the plugin page says about a plugin's parts, worked out from the plugin as the API answers it.

import type {
  HarnessId,
  PluginComponentKind,
  PluginConnection,
  PluginDetail,
  PluginDetailComponent,
  PluginUse,
} from '@keelgate/shared/api';

export const HARNESSES: { id: HarnessId; name: string }[] = [
  { id: 'claude-code', name: 'Claude Code' },
  { id: 'codex', name: 'Codex' },
  { id: 'opencode', name: 'OpenCode' },
];

const FORMATS: Record<string, string> = {
  claude: 'Claude Code',
  codex: 'Codex',
  cursor: 'Cursor',
  copilot: 'GitHub Copilot',
};

export const formatName = (format: string) => FORMATS[format] ?? format;

const KINDS: Record<PluginComponentKind, [one: string, many: string]> = {
  command: ['Command', 'Commands'],
  agent: ['Agent', 'Agents'],
  rule: ['Rule', 'Rules'],
  hook: ['Hook', 'Hooks'],
  mcp_server: ['MCP server', 'MCP servers'],
  lsp_server: ['Language server', 'Language servers'],
  output_style: ['Output style', 'Output styles'],
  app: ['App', 'Apps'],
  extension: ['Extension', 'Extensions'],
  theme: ['Theme', 'Themes'],
  monitor: ['Monitor', 'Monitors'],
  workflow: ['Workflow', 'Workflows'],
  bin: ['Command line program', 'Command line programs'],
  channel: ['Channel', 'Channels'],
  eval: ['Eval', 'Evals'],
  mod: ['Mod', 'Mods'],
  other: ['Other file', 'Other files'],
};

export const kindName = (kind: PluginComponentKind) => KINDS[kind]?.[0] ?? kind;

export const isLocalServer = (part: PluginDetailComponent) =>
  part.kind === 'mcp_server' && part.server?.transport === 'stdio';
export const isRemoteServer = (part: PluginDetailComponent) =>
  part.kind === 'mcp_server' && !!part.server && part.server.transport !== 'stdio';
export const isProgram = (part: PluginDetailComponent) =>
  part.kind === 'hook' || isLocalServer(part);

/** The kinds with a section of their own; every other kind is listed under "Other parts". */
export const isOtherPart = (part: PluginDetailComponent) =>
  !['command', 'agent', 'rule', 'hook', 'mcp_server'].includes(part.kind);

export interface Cell {
  harness: HarnessId;
  state: PluginUse['state'] | 'blocked' | 'accepted';
  word: string;
  notes: string[];
}

export interface MatrixRow {
  key: string;
  label: string;
  count: number;
  cells: Cell[];
}

const WORDS: Record<Cell['state'], string> = {
  yes: 'Yes',
  accept: 'After you accept it',
  accepted: 'Yes, accepted',
  gateway: 'Through the tool gateway',
  blocked: 'Waits for an option',
  no: 'No',
};

interface Part {
  uses: PluginUse[];
  blocked?: string;
  accepted?: boolean;
  connected?: boolean;
}

function cell(parts: Part[], harness: HarnessId): Cell {
  const uses = parts.map((part) => ({
    part,
    use: part.uses.find((u) => u.harness === harness),
  }));
  const used = uses.filter((u) => u.use && u.use.state !== 'no');
  const unused = uses.filter((u) => !u.use || u.use.state === 'no');
  const notes: string[] = [];
  const reason = unused.find((u) => u.use?.note)?.use?.note;
  if (used.length === 0) {
    if (reason) notes.push(reason);
    return { harness, state: 'no', word: WORDS.no, notes };
  }
  const total = uses.length;
  if (unused.length) {
    notes.push(`${unused.length} of ${total} not used.${reason ? ` ${reason}` : ''}`);
  }
  const blocked = used.filter((u) => u.part.blocked).length;
  let state: Cell['state'] = used[0]!.use!.state;
  if (blocked === used.length) state = 'blocked';
  else if (blocked) notes.push(`${blocked} of ${used.length} waits for an option.`);
  if (state === 'accept') {
    const accepted = used.filter((u) => u.part.accepted).length;
    if (accepted === used.length) state = 'accepted';
    else if (accepted) notes.push(`${accepted} of ${used.length} accepted.`);
  }
  if (state === 'gateway') {
    const connected = used.filter((u) => u.part.connected).length;
    notes.push(`${connected} of ${used.length} connected.`);
  }
  const limit = used.find((u) => u.use?.note)?.use?.note;
  if (limit) notes.push(limit);
  return { harness, state, word: WORDS[state], notes };
}

/** One row for each kind of part the plugin has, with what each harness does with it. */
export function supportRows(plugin: PluginDetail, servers?: string[]): MatrixRow[] {
  const asPart = (c: PluginDetailComponent): Part => ({
    uses: c.uses,
    blocked: c.blocked,
    accepted: c.acceptance?.accepted,
    connected: connectionOf(c, servers)?.state === 'connected',
  });
  const rows: [string, string, Part[]][] = [
    ['skills', 'Skills', plugin.skills.map(() => ({ uses: plugin.skillUses }))],
    ...(
      [
        ['commands', 'Commands', (c) => c.kind === 'command'],
        ['agents', 'Agents', (c) => c.kind === 'agent'],
        ['rules', 'Rules', (c) => c.kind === 'rule'],
        ['hooks', 'Hooks', (c) => c.kind === 'hook'],
        ['local', 'Local MCP servers', isLocalServer],
        ['remote', 'Remote MCP servers', isRemoteServer],
        ['other', 'Other parts', isOtherPart],
      ] as [string, string, (c: PluginDetailComponent) => boolean][]
    ).map(([key, label, is]): [string, string, Part[]] => [
      key,
      label,
      plugin.components.filter(is).map(asPart),
    ]),
  ];
  return rows
    .filter(([, , parts]) => parts.length > 0)
    .map(([key, label, parts]) => ({
      key,
      label,
      count: parts.length,
      cells: HARNESSES.map(({ id }) => cell(parts, id)),
    }));
}

/** A connection whose MCP server the tenant no longer has counts as not connected. */
export function connectionOf(
  part: PluginDetailComponent,
  servers: string[] | undefined,
): PluginConnection | undefined {
  const connection = part.connection;
  if (!connection?.server || !servers || servers.includes(connection.server)) return connection;
  if (connection.state !== 'connected' && connection.state !== 'changed') return connection;
  return {
    state: 'not_connected',
    digest: connection.digest,
    reason: `The MCP server “${connection.server}” it was connected as is gone.`,
  };
}

/** The name each harness gives a skill, command or agent of a plugin. */
export function harnessNames(kind: 'skill' | 'command' | 'agent', plugin: string, name: string) {
  const names = {
    skill: [`${plugin}:${name}`, `$${plugin}:${name}`, name],
    command: [`/${plugin}:${name}`, `$${plugin}:${name}`, `/${plugin}/${name}`],
    agent: [`${plugin}:${name}`, `${plugin}-${name}`, `${plugin}-${name}`],
  }[kind];
  return HARNESSES.map((harness, i) => ({ ...harness, value: names[i]! }));
}

const EVENTS: Record<string, string> = {
  PreToolUse: 'Before a tool runs',
  PostToolUse: 'After a tool runs',
  PostToolUseFailure: 'After a tool fails',
  UserPromptSubmit: 'When a prompt is sent',
  SessionStart: 'When the session starts',
  SessionEnd: 'When the session ends',
  Stop: 'When the agent is about to stop',
  SubagentStop: 'When a subagent is about to stop',
  PreCompact: 'Before the context is compacted',
  Notification: 'When the agent sends a notification',
  PermissionRequest: 'When a permission is asked for',
  beforeShellExecution: 'Before a shell command runs',
  afterFileEdit: 'After a file is edited',
};

/** A hook's event and matcher as a sentence. */
export function eventWords(event: string, matcher?: string): string {
  const when = EVENTS[event] ?? `On ${event}`;
  if (!matcher || matcher === '*') return when;
  return `${when}, for ${matcher}`;
}

const ROOT_PATH = /\$\{?[A-Z_]*PLUGIN_ROOT\}?["']?\/([^\s"'`;|&<>)]+)/g;

/** The files of the plugin that a command names. */
export function scriptsOf(part: PluginDetailComponent, files: Set<string>): string[] {
  const command = part.hook ?? part.server;
  const words = [command?.command ?? '', ...(command?.args ?? [])].join(' ');
  const named = [
    ...[...words.matchAll(ROOT_PATH)].map((match) => match[1]!),
    ...words.split(/[\s"'`;|&<>()]+/).map((word) => word.replace(/^\.\//, '')),
  ];
  return [...new Set(named.filter((path) => files.has(path)))];
}

/** The command line of a hook or a local server, exactly as it is run. */
export function commandLine(part: PluginDetailComponent): string {
  const command = part.hook ?? part.server;
  const args = (command?.args ?? []).map((arg) =>
    /^[\w@%+=:,./-]+$/.test(arg) ? arg : JSON.stringify(arg),
  );
  return [command?.command, ...args].filter(Boolean).join(' ');
}

export interface Decision {
  section: 'programs' | 'servers' | 'options';
  words: string;
}

/** What waits for someone, with the section where it is settled. */
export function decisionsOf(plugin: PluginDetail, servers?: string[]): Decision[] {
  const programs = plugin.components.filter((c) => c.acceptance && !c.acceptance.accepted).length;
  const remote = plugin.components.filter((c) =>
    ['not_connected', 'changed'].includes(connectionOf(c, servers)?.state ?? ''),
  ).length;
  const options = (plugin.options ?? []).filter(
    (o) => o.required && !o.sensitive && !o.set && o.default === undefined,
  ).length;
  const all: [number, Decision['section'], string][] = [
    [programs, 'programs', programs === 1 ? '1 program waits' : `${programs} programs wait`],
    [remote, 'servers', remote === 1 ? '1 server to connect' : `${remote} servers to connect`],
    [options, 'options', options === 1 ? '1 option is empty' : `${options} options are empty`],
  ];
  return all.filter(([n]) => n > 0).map(([, section, words]) => ({ section, words }));
}
