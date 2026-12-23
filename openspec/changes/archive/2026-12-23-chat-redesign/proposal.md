## Why

Chat starts work with one composer. The composer, the agent picker and the hand-over to the run stay. Seen in `pages-chat--*` on 2026-12-22:

- The page asks "What should we work on next, Sam?" and the field asks "What should Coder work on?". The same question twice.
- Nothing tells a new person what the chosen agent is for or may touch. The picker shows names only until it is opened.
- The way out reads "Home", while it leads to Runs.
- "No agents to start" is a card in the middle of an empty page whose text offers two ways out and one button.
- The send button has no hint that Enter sends and Shift+Enter adds a line.

It answers "Who is this agent?" and "What can it access?" before a person starts it.

## What Changes

- The heading stays. The field reads "Describe the task". Under the composer, one line says what the chosen agent does and how it acts (as itself, or for you), with a link to its page.
- The way out reads "Runs".
- The empty states follow the common pattern.
- The keys are named beside the send button on devices with a keyboard.

## Capabilities

### New Capabilities

- `chat`: starting a run from the chat page.

### Modified Capabilities

None.

## Impact

- Code: `frontend/src/app/(chat)/chat/_components`. No API change.

## Out of scope

- Suggested prompts. Agents have no such data today.
