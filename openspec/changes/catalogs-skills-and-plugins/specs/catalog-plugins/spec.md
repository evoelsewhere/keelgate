## ADDED Requirements

### Requirement: Read a plugin whole

An import SHALL read the skills, commands, agents, rules, hooks and servers of a plugin in the formats of Claude Code, Codex, Cursor and Copilot.

#### Scenario: A plugin without skills

- **WHEN** a person imports a plugin that has only commands
- **THEN** it is imported, and its page lists the commands

#### Scenario: Files at the root of the repository

- **WHEN** a plugin of `github/awesome-copilot` names skills that lie outside its folder
- **THEN** the plugin has these skills

#### Scenario: A part that cannot be read

- **WHEN** the file of a plugin's hooks is not valid JSON
- **THEN** the page names the file and the problem, and the other parts are imported

#### Scenario: A credential in a server's definition

- **WHEN** a server of the plugin has a header with a token
- **THEN** no answer of the API and no page holds the token as part of the definition

### Requirement: Say what each harness uses

The console SHALL show for each kind of part of a plugin whether Claude Code, Codex and OpenCode use it, and why not.

#### Scenario: Hooks on Codex

- **WHEN** a person opens a plugin with hooks
- **THEN** the page says that hooks run on Claude Code after an admin accepted them, and not on Codex and OpenCode

### Requirement: Run nothing that nobody accepted

A hook or a local server of a plugin SHALL run only after a person with `skills:write` accepted it at the plugin's present content, and only in the sandbox of the run.

#### Scenario: After the import

- **WHEN** a plugin with a hook was imported and a run starts with it
- **THEN** the hook does not run, and the run says that it waits for an admin

#### Scenario: The plugin changed

- **WHEN** an update changes any file of the plugin
- **THEN** its programs do not run until someone accepts them again

#### Scenario: Accepted from an old page

- **WHEN** a person accepts a program whose plugin changed since the page was opened
- **THEN** the console refuses it and shows the new version

#### Scenario: No permission

- **WHEN** a person without `skills:write` opens the plugin
- **THEN** the page shows which programs are accepted and by whom, and offers no change

#### Scenario: A hook refuses a command

- **WHEN** an accepted `PreToolUse` hook of a Claude Code agent ends with exit code 2
- **THEN** the command does not run, and the agent reads the hook's message

#### Scenario: Before there is a sandbox

- **WHEN** an event fires and the run has no sandbox
- **THEN** no hook runs, and no sandbox is started for it

### Requirement: Connect a remote server through the tool gateway

A remote server of a plugin SHALL reach an agent only as a server of the tool gateway that an admin added, and by tool grant.

#### Scenario: Add it

- **WHEN** an admin selects "Add to the tool gateway" on a remote server
- **THEN** the form for MCP servers opens with its name and address, and with empty credentials

#### Scenario: Assign the plugin alone

- **WHEN** an agent gets a bundle with the plugin and has no grant for the server's tools
- **THEN** a run of the agent has none of these tools

### Requirement: Know what a run got

A run's page SHALL list the plugins the run started with, and for each part whether it was delivered.

#### Scenario: A part left out

- **WHEN** a run on Codex started with a plugin that has a hook
- **THEN** the run's page names the hook as not used, with the reason
