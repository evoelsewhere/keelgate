# catalog-plugins Specification

## Purpose

What a person can do with a plugin in Catalogs: import it whole, see what each harness uses, accept its programs, connect its servers and fill in its options.

## Requirements

### Requirement: Read a plugin whole

An import SHALL read the skills, commands, agents, rules, hooks and servers of a plugin in the formats of Claude Code, Codex, Cursor and Copilot.

#### Scenario: A plugin without skills

- **WHEN** a person imports a plugin that has only commands
- **THEN** it is imported, and its page lists the commands

#### Scenario: A plugin that no harness uses

- **WHEN** every part of a plugin is one that no harness uses
- **THEN** it is imported with all its parts and files, the import says that no harness uses a part of it, and no bundle is made of it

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

#### Scenario: An option changed

- **WHEN** someone changes any option of a plugin with an accepted hook
- **THEN** the hook does not run until someone accepts it again, because its script can read every option

#### Scenario: Accepted from an old page

- **WHEN** a person accepts a program whose plugin changed since the page was opened
- **THEN** the console refuses it and shows the new version

#### Scenario: No permission

- **WHEN** a person without `skills:write` opens the plugin
- **THEN** the page shows which programs are accepted and by whom, and offers no change

#### Scenario: A hook refuses a command

- **WHEN** an accepted `PreToolUse` hook of a Claude Code agent ends with exit code 2
- **THEN** the command does not run, and the agent reads the hook's message

#### Scenario: A hook that fails

- **WHEN** an accepted hook ends with an error other than exit code 2 or takes too long
- **THEN** the agent goes on, and every place where a hook can be accepted says that a hook is not a security barrier

#### Scenario: Before there is a sandbox

- **WHEN** an event fires and the run has no sandbox
- **THEN** no hook runs, and no sandbox is started for it

### Requirement: Connect a remote server through the tool gateway

A remote server of a plugin SHALL reach an agent only as an MCP server that an admin connected, and by tool grant. The plugin's page SHALL show each server as connected, not connected, changed or not possible, with the reason.

#### Scenario: Connect

- **WHEN** an admin selects "Connect" on a remote server
- **THEN** the form for MCP servers opens with its name, address and header names, and every secret field is empty

#### Scenario: After saving

- **WHEN** the admin saved the server
- **THEN** the plugin's page shows it as connected and leads to granting its tools

#### Scenario: It cannot be connected

- **WHEN** the address is not `https`, is private, or needs an option without a value
- **THEN** the page says so in place of "Connect"

#### Scenario: An update changes the address

- **WHEN** an accepted update gives a connected server another address
- **THEN** the MCP server keeps its address, and the page shows the difference and asks for a review

#### Scenario: Assign the plugin alone

- **WHEN** an agent gets a bundle with the plugin and has no grant for the server's tools
- **THEN** a run of the agent has none of these tools, and the settings of the agent name the server whose tools it lacks

### Requirement: Fill in options

The console SHALL let a person with `skills:write` set the options of a plugin that are not secret, checked against their type.

#### Scenario: A wrong value

- **WHEN** a person enters text for an option of the type number
- **THEN** the option is not saved and the field says why

#### Scenario: A secret option

- **WHEN** a plugin has an option that is marked as sensitive
- **THEN** the options have no field for it, and the form of the MCP server that uses it has an empty secret field with its title

#### Scenario: An empty option

- **WHEN** a hook needs an option without a value and without a default
- **THEN** the hook stays off, also when it is accepted, and the page names the option

### Requirement: Know what a run got

A run's page SHALL list the plugins the run started with, and for each part whether it was delivered.

#### Scenario: A part left out

- **WHEN** a run on Codex started with a plugin that has a hook
- **THEN** the run's page names the hook as not used, with the reason
