## Context

Follows `portal-page-patterns` (`Wizard`, `FactList`).

## Decisions

### Configure

- Header: "Configure Code Reviewer". No subtitle, the slug is a fact in Identity.
- Rail 13rem: 14 px items with an icon, 36 px high, neutral selection, no connector, no second line. "Delete agent" is the last item after a space, in the normal ink; red belongs to the button.
- Below `lg` the rail is a select, as now.
- Footer: empty until something changes; then "2 unsaved changes" left, Discard (outline) and Save changes (primary) right. "Close" goes; the header has the close button.
- Leave dialog: "Save your changes?" / "You changed the instructions and the run budget." / Save changes, Discard, Keep editing.
- Identity: Display name and Description as fields. Slug and "Acts as" as `FactList` ("Itself, with its own access. Set when the agent was created."). Slug has copy.

### Option rows

Framework, model, server, connection and bundle options: hairline row, radio or checkbox at the left, name 14/500, detail 13 muted, count and chevron at the right. Selected: `--color-surface-overlay` background and the control in the accent. No blue fill, no blue border, no icon tile, no status dot without words. Unavailable: "Not reachable" in words.
Model groups use sentence-case vendor names. When there are more than 8 models a search field appears.

### Guardrails

Rows in one card with dividers: switch left, name and one sentence, inputs right (under the text on a phone). "Platform default when off" is said once above the list. Capacity has no switch, because it cannot be turned off. The Planned block goes.

### Builder

- Header: "New agent", state "Draft saved" at the right, close. No draft id.
- Steps from the shared `Wizard`. The rail's "Identity-first" box goes; its sentence moves to the Identity step's description: "Every agent has its own identity. Access is checked before each action."
- Review: five groups, each with an "Edit" that opens the step owning its fields. "Who it is" (Identity): name, slug, acts as. "How it behaves" (Behaviour): model, framework, then the instructions, first 6 lines with "Show all". "Skills" (Skills). "What it can use" (Tools & access): tools with their scopes, connections, hosts, environments. "Limits" (Guardrails): budgets, capacity, loop limits.
- Primary at the end: "Create agent".

### Phone

Dialogs are full height. Step line "Step 3 of 6: Skills" under the title. Footer: Back icon button and a growing Continue.

### Stories

Today only the Skills step has stories. Add one per builder step, plus a catalogue that did not load, a failed submit and success.

### A save the server refuses

Saving waits for the answer. A 503 (the policy service is away, nothing was saved) and a 409 (the agent is being deleted) keep the dialog open with every edit in place, and the footer shows the server's message. "Saved" shows only after a success. Two stories: refused with 503, refused with 409.
