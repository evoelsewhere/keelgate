# Repository Content in a Run

**Status:** Accepted  
**Date:** 2026-12-23  
**Deciders:** khuonghung  
**Technical Story:** [Catalogs PRD](../prd/catalogs.md), US-008

---

## Context

A repository often holds skills, commands, agents and instructions for coding agents, in the folders of one tool or several. [Skill Bundles](2026-11-26-skill-bundles.md), decision 7, announces the skills of a cloned repository as text after a command. It rejected native loading for two reasons: no harness loaded skills from a repository that is cloned during the run, and the repository is not known before the start.

Both were checked again on 2026-12-23, with the versions of the session-manager image and a model that records requests:

| | Claude Code 2.1.355 | Codex 0.179.0 | OpenCode 1.19.6 |
| --- | --- | --- | --- |
| A skill in `.claude/skills` of a repository cloned during the run | Loaded when the agent first opens a file there with its own tools, also from a package below the root. Listed with its folder | Not found | Not found |
| `CLAUDE.md` of that repository | Read at the same moment | Not read | Not read |
| Its commands and agents | Not found | Not found | Not found |
| New folders for a session that is resumed (read in the adapters, not tried) | Yes | Keeps the folders it started with | Yes, its process starts again |

So the first reason no longer holds for skills in Claude Code, and holds for everything else. The second holds for a run that a person starts with a sentence. A run from a GitHub trigger, and a message that tags a repository, name it before the start.

A repository is not reviewed by an admin. Whoever can open a pull request can change what a checkout holds.

### Goals

*   What a repository says to agents reaches the agent natively, in each harness, whatever tool it was written for.
*   Nothing of a repository runs by itself, and nothing of it changes the harness, the agent's access or the platform's instructions.
*   A person sees what came from which repository and commit.

---

## Considered Options

### Decision 1: How content of a known repository gets into the session

*   **Option A (chosen):** skills-service reads the repository before the start, as it reads a plugin, and session-manager delivers its text parts as one more plugin folder. The names carry the repository.
*   **Option B (rejected):** Check it out first and start the harness in it. The harness would read the repository's settings, which can set environment variables and permissions, and its hooks and servers. Each harness reads only its own format. The start would wait for a sandbox and a clone, also in a run that needs neither.
*   **Option C (rejected):** Restart the harness after a clone and resume the session with the new folder. Codex keeps its old folders, and a turn would end for it.

### Decision 2: Which commit

*   **Option A (chosen):** The head of the default branch. It holds what the repository's maintainers merged.
*   **Option B (rejected):** The commit of the pull request. Its author would write instructions for the agent that reviews it.

### Decision 3: Programs

*   **Option A (chosen):** Never. Hooks, MCP servers and settings of a repository are named and not used.
*   **Option B (rejected for now):** For repositories that an admin names as trusted. The way to run a team's own hook exists: import the repository in Catalogs and accept the hook there, at a commit.

---

## Decision

### 1. Before the start

When a run starts, keelgate-agents takes the repositories it knows: those of the run's own GitHub sources and those tagged in the first message, up to three. skills-service reads the default branch and looks, at the root and in packages up to four folders deep, for:

| Kind | Places |
| --- | --- |
| Skills | `.claude/skills`, `.agents/skills`, `.codex/skills`, `.cursor/skills`, `.github/skills`, `.opencode/skill` |
| Commands | `.claude/commands`, `.cursor/commands`, `.opencode/command`, `.github/prompts` |
| Agents | `.claude/agents`, `.codex/agents` (TOML), `.cursor/agents`, `.github/agents`, `.opencode/agent` |
| Rules | `.claude/rules`, `.cursor/rules`, `.github/instructions` |

They become one plugin named after the repository, with the delivery of [Catalogs](2026-12-23-catalogs-skills-and-plugins.md): `/api:review` in Claude Code, `$api:review` in Codex, `/api/review` in OpenCode. A part of a package has the package in its name.

Instruction files such as `CLAUDE.md` and `AGENTS.md` are not in it. They belong to the checkout, where Claude Code reads them and the announcement names them.

The read uses no token, or the token of the GitHub integration whose connection the agent holds. So a run learns nothing from a repository that its agent cannot read. The files are given only to the agent and the run they were read for, although the tenant's cache holds them longer: another agent that knows the commit gets the same answer as for a commit that was never read. A delegated run reads public repositories only: it may read what its delegator may, and only the gateway checks that, when the agent clones. The read has 15 seconds and limits of 500 files and 4 MiB. When it fails, the run starts without it and says so. The result is kept in the cache for the commit, also that a commit is over the limits, for an hour. The reads for runs have slots of their own, so that an import does not hold up a start.

### 2. After a clone

The announcement stays, for repositories that nobody named before and for what a harness does not load. It now covers commands, agents, rules and instruction files as well as skills, the folders of all five tools, and packages below the root. It names hooks, settings and server files as not used. Claude Code also keeps its own discovery of skills and `CLAUDE.md` near the files it opens.

### 3. What a repository cannot do

*   **Run something.** The parts are text. The clean plugin folder has no hook or server, hooks other than the platform's stay off, and `strictMcpConfig` stays on.
*   **Change the harness.** The harness starts in the run's workspace and never in a checkout, so no settings file of a repository is read. The settings that lock the harness are unchanged.
*   **Take a name.** Its parts always have the repository's name in front. When a catalog plugin has the same name, the repository gets its owner's name as well.
*   **Replace instructions.** Its rules follow the platform's and the agent's own instructions, in a section that names the repository.
*   **Leave its folder.** Links are not followed.

### 4. The setting

An agent has "Use what the repository brings", and the organization has a default, which is on. Off means that nothing is read before the start and nothing is announced. Claude Code then gets no project settings, so that it does not find skills and `CLAUDE.md` in a checkout by itself. The skills that are in a bundle alone come as a plugin folder named `catalog` in that case.

### 5. On the run

The run's record lists a repository as a plugin with origin `repository`, its commit, and every part with what became of it. The page shows catalog items and repository items apart, and offers "Import from this repository", which opens the import of Catalogs with the address filled in.

### 6. With the setup script of an environment

Another decision of the same day, on environment software and sizes, lets a setup script check out a repository into the home folder of the sandbox before the agent's first command. The harness does not see that folder, and it does not need to: a known repository is read from GitHub. The announcement looks for checkouts in the home folder as well as in the run's working folder. The platform's own commands, such as that script and the probe of the network, get no announcement, so that the agent's first command does.

---

## Validation

*   One repository for each format gives the same three skills, command and agent in each harness.
*   A monorepo gives the parts of two packages with different names.
*   A hostile repository with hooks, a settings file that turns permissions off, an MCP server, a skill named like a catalog skill and links out of the repository starts nothing, changes no setting, and shows each of these on the run as not used.
*   A private repository that the agent has no connection to is not read.
*   With the setting off, no request leaves and no line is announced.

---

## Consequences

### Positive

*   A review agent that a trigger starts knows the team's commands and agents in its first turn.
*   Codex and OpenCode agents get what was written for Claude Code or Cursor, and the reverse.

### Negative

*   A change in the pull request itself, to a skill for example, is seen only after a merge, or as an announcement.
*   Repositories on other hosts than GitHub have the announcement only.
*   A skill of a checkout that Claude Code finds by itself has the name of its folder in front when a catalog skill has the same name, such as `sandbox/api:pdf`. Claude Code tells the model to prefer it for files in that folder.
*   Claude Code can list a skill twice: from the snapshot with the repository's name, and from the checkout with its folder.

### Neutral

*   The start of a run with a known repository waits up to 15 seconds for GitHub, and usually for the cache.

---

## Related Decisions

*   [Catalogs: Skills and Plugins](2026-12-23-catalogs-skills-and-plugins.md): the reader, the clean plugin folder and the names.
*   [Skill Bundles](2026-11-26-skill-bundles.md): its decision 7 is extended here.
*   [Per-Session Home Isolation](2026-06-04-per-session-home-isolation.md): why the harness's settings are fixed.
