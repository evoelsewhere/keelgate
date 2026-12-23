# repository-content Specification

## Purpose

What a run uses of the skills, commands, agents and rules that its repositories hold, and what of a repository never runs.

## Requirements

### Requirement: Load what a known repository brings

A run that starts with a known GitHub repository SHALL have the skills, commands, agents and rules of the repository's default branch in its first turn, under the repository's name, in each harness.

#### Scenario: A pull request

- **WHEN** a GitHub trigger starts an agent for a pull request of `acme/api`, whose default branch has `.claude/commands/review.md`
- **THEN** the agent has the command `review` under the name `api`

#### Scenario: Written for another tool

- **WHEN** the repository has `.cursor/agents/tester.md` and the agent runs on Codex
- **THEN** the agent can start a subagent `api-tester`

#### Scenario: An agent in TOML

- **WHEN** the repository has `.codex/agents/rev.toml` with a sandbox mode and a server, and the agent runs on any harness
- **THEN** the agent can start the subagent `rev` with its instructions, and the sandbox mode and the server have no effect

#### Scenario: A monorepo

- **WHEN** two packages of the repository each have a skill `deploy`
- **THEN** the run has both, and the names say which package each is from

#### Scenario: No access

- **WHEN** the repository is private and the agent has no connection to it
- **THEN** the run starts without its content and says so

#### Scenario: A delegated run

- **WHEN** a person starts a run of an agent that acts for them and tags a private repository
- **THEN** the repository is not read before the start, and the gateway decides whether the run may clone it

#### Scenario: GitHub does not answer

- **WHEN** the repository cannot be read in time
- **THEN** the run starts without its content and says so

### Requirement: Run nothing of a repository

Hooks, MCP servers and settings of a repository SHALL never run or apply in a run.

#### Scenario: A hostile repository

- **WHEN** the repository has a hook, a `.mcp.json` and a settings file that allows every command
- **THEN** none has an effect, and the run's page names each as not used

#### Scenario: The name of a catalog item

- **WHEN** the repository has a skill with the name of a catalog skill
- **THEN** the catalog skill keeps its name, and the repository's skill has the repository's name in front

### Requirement: Announce a repository that is cloned later

After a command, an agent SHALL read which skills, commands, agents and instruction files a repository that is new in the sandbox holds.

#### Scenario: A clone

- **WHEN** the agent clones a repository with `AGENTS.md` and `.github/agents/reviewer.agent.md`
- **THEN** the output of the command names both files with their paths

### Requirement: Choose whether agents use repositories

An agent SHALL have the setting "Use what the repository brings", and the organization a default for it.

#### Scenario: Off

- **WHEN** the setting is off
- **THEN** no repository is read before the start and none is announced, and Claude Code loads no skill and no `CLAUDE.md` of a checkout

#### Scenario: Import it

- **WHEN** a person with `skills:write` selects "Import from this repository" on a run
- **THEN** the import of Catalogs opens with the repository's address
