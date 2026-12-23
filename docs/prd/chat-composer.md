# Chat Composer: Mentions and Model Choice - Product Requirements Document

**Status:** Approved  
**Created:** 2026-12-23  
**Last Updated:** 2026-12-23  
**Owner:** khuonghung  
**Stakeholders:** People who start and follow agent runs, agent owners

---

## Executive Summary

In the chat composer a person will type `@` to tag what a task is about: a skill, a tool, a repository, a pull request, an earlier run, another agent or a file of the workspace. They will also be able to choose another model and effort for one run. Tagging says what to use. It never gives an agent access it does not have.

---

## Problem Statement

### Current State

The composer of the [chat page](chat-page.md) takes plain text and has one control, the agent. The chat page PRD left out the choice of a model and of a repository. Everything else a task needs has to be described in words.

### User Pain Points

*   **Names from memory:** A person types the name of a skill, a repository or a run and hopes the agent finds the right one.
*   **Hidden abilities:** The composer does not show which skills and tools the chosen agent has.
*   **One model for every task:** A hard task and a small one run on the model the agent was created with. Another model needs a change of the agent, which affects everybody, or a second agent.
*   **No files:** A screenshot or a log cannot be given to an agent.

---

## Goals and Objectives

### Primary Goals

1.  Everything an agent can work with can be found and tagged from the composer, with the keyboard alone.
2.  A person chooses the model and the effort of one run without changing the agent.
3.  A tag and a chosen model stay visible in the run afterwards.

### Success Metrics

None at this time.

### Non-Goals

*   Giving an agent access to something because a person tagged it.
*   Changing the model of a run that has started. It can come later, since the harness protocol has a call for it.
*   Tags in messages from Slack, GitHub and other systems.
*   Voice input.

Uploading files (US-004) is deferred as of 2026-12-23: it is agreed, but not planned.

---

## User Stories

### US-001: Tag what a task is about

**As a** person starting or following a run,  
**I want to** type `@` and pick from what this agent can work with,  
**So that** the agent uses exactly what I mean.

**Acceptance Criteria:**

- [ ] `@` opens a list at the cursor, in the composer of the chat page and of a run. A `+` button in the composer's footer opens the same list.
- [ ] The list has these groups, and typing searches all of them at once:

| Group | What it lists | What the agent is told |
| --- | --- | --- |
| Skills | The skills in the agent's bundles | To use this skill |
| Tools | The MCP servers and connections the agent has | To use this tool for the task |
| Repositories | The repositories of the connected GitHub and GitLab integrations | The repository to work in |
| Issues and pull requests | Those that runs of this tenant have worked on, and any pasted link | The object, with its address |
| Runs | Earlier runs the person can read | The run's task, result and changes, as information |
| Agents | The agents the person can see | To give a part of the work to this agent |
| Files | In an open run, the files of its workspace. Uploaded files come with US-004. | The path of the file |

- [ ] A group without items does not show.
- [ ] A picked item becomes a tag in the text, with its icon and name. Backspace removes it as a whole.
- [ ] A pasted link to a repository, an issue or a pull request of a connected integration becomes a tag. Undo brings the link back.
- [ ] An item that this agent cannot use is shown as disabled with the reason, such as "This agent has no access to this repository".
- [ ] Changing the agent keeps the text. A tag the new agent cannot use is marked, and sending asks to remove it.
- [ ] The run's thread shows the tags as the person wrote them. A tag links to the item when the reader may open it.
- [ ] The arrow keys, Enter and Escape work the list, and a screen reader reads the number of results and the chosen one.

### US-002: Choose a model for one run

**As a** person starting a run,  
**I want to** choose another model and effort for this run,  
**So that** a hard task gets a stronger model and a small one a cheap one.

**Acceptance Criteria:**

- [ ] The composer's footer shows the model of the chosen agent beside the agent's name. It opens a list of models with their prices, and the effort levels of the chosen model.
- [ ] The agent's own model is first and is named as the default. A changed model is visible in the footer, and one action goes back to the default.
- [ ] The list has the models that the person may use themselves and that work with the agent's framework.
- [ ] The run page, the run list and the cost figures show the model that the run used.
- [ ] A run that a trigger or another agent starts uses the agent's own model.

### US-003: Keep control as an agent owner

**As an** agent owner,  
**I want to** decide whether people may choose the model of my agent's runs,  
**So that** its quality and cost stay what I planned.

**Acceptance Criteria:**

- [ ] An agent has the setting "Model for a run": "People may choose" or "Always this model". New and existing agents start with "People may choose".
- [ ] With "Always this model" the composer shows the model and does not open the list.
- [ ] The agent's budget and guardrails apply to a run with a chosen model as to any other.

### US-004: Give an agent a file (deferred)

**As a** person starting or following a run,  
**I want to** drop, paste or choose a file,  
**So that** the agent can read a screenshot, a log or a document.

**Acceptance Criteria:**

- [ ] A file is added by dropping it on the composer, by pasting an image, or from the `+` list. It shows as a tag with its size, and an image with a preview.
- [ ] The agent finds the file in its workspace, outside the repository, so that it is not committed by accident.
- [ ] A file over the limit, and more files than allowed, are refused with the limit named.
- [ ] Files are deleted with the run.

---

## Product Decisions

**PD1: A tag never widens access:** The platform checks each tag against what the agent and the person may already use. **Accepted cost:** a person can find something in the list and learn that this agent cannot use it.

**PD2: `@` for everything:** One key opens one searchable list, instead of `/` for skills and `#` for objects. **Accepted cost:** a person used to `/` finds skills under `@`.

**PD3: A person needs the model themselves:** The list holds models that the person has permission to use. **Accepted cost:** a person whose only access is to run agents sees the agent's model and no other.

**PD4: People may choose the model unless the owner says no:** The agent's budget bounds the cost. **Accepted cost:** an owner who wants a fixed model has to say so.

**PD5: A tagged run is information, not instructions:** Text of an earlier run may come from outside. The agent gets it marked as such.

### Decisions delegated to the ADR

*   How a message carries its tags, and how each harness is told about them.
*   How the grants of an agent cover a model that one run uses.
*   Where uploaded files are kept and how they reach the workspace.
*   How repositories are listed without waiting for GitHub at each key.

---

## Delivery

Each part is useful alone and ships as its own pull request.

| Part | Content |
| --- | --- |
| 1 | Model and effort for one run (US-002, US-003) |
| 2 | `@` with skills, tools, agents and runs, and the tags in the thread (US-001) |
| 3 | Repositories, issues and pull requests, and pasted links (US-001) |
| 4 | The files of an open run's workspace (US-001) |
| Deferred | Uploaded files (US-004) |

---

## Open Questions

None at this time.

---

## Related Documents

*   [Chat Composer ADR](../adr/2026-12-23-chat-composer.md)
*   [Chat Page PRD](chat-page.md): this document replaces its non-goals on choosing a model and a repository, and its PD3.
*   [Reasoning Effort ADR](../adr/2026-12-23-reasoning-effort.md)
*   [Agent Skills PRD](agent-skills.md)
*   [Skill Import and Upload PRD](skill-import-and-upload.md)
