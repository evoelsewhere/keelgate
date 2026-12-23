## Context

Follows `portal-page-patterns`.

## Decisions

### Catalog

```
Skills                                                      [New bundle]
Instructions and files your agents can load for a task.
Catalog | Bundles
[Search skills...] [All 20|anthropics/skills 12|obra/superpowers 4|Favourites 4] [list|cards]
Algorithmic art        Creates algorithmic art with p5.js using     anthropics/skills   Design studio  <3
                       seeded randomness and interactive ...
```

- List columns: Name 14rem (14/500), Description `minmax(0,1fr)` two lines, Source 12rem, Bundles 10rem ("Design studio +1"), favourite 2.5rem. Row 64 px. No icon tile, no "External" badge; "Internal" shows only when a skill is internal and both kinds exist.
- Cards: three columns from `xl`, name, three-line description, source; the whole card is the link; favourite top right.
- Phone: rows with name, two-line description, source; favourite 44 px.
- "New bundle" is the primary action on both tabs for people who may.

### Skill page

- Header: name; facts Source (link), Version, Slug (copy); action "Add to bundle" primary, "Share" and favourite as icon buttons, "View source" as outline.
- Description in full, max 72 characters per line, above the tabs.
- Tabs Overview, Files, Usage stay. Right column: "In bundles" (rows with agent counts), "Tools it asks for" (names; "None"), "Details" (ref, commit, folder, tags, synced).
- SKILL.md card: title, size, Rendered/Raw, copy. "Expand" reads "Show all 55 lines".

### Bundles

- List columns: Bundle (name, description), Skills ("4 skills" and the first two names as text), Agents (up to 3 marks with "+n" and names for screen readers, "Not used yet"), Updated.
- Page: Edit as outline, menu with Delete; primary none. Skills list numbered only if the order matters to the agent; the code keeps an order, so show it as a quiet number.
- Agents card: mark, name, status in words, last run.
- Bundle wizard: shared steps; the skill picker uses the option rows of `agents-setup-redesign`.

### States

- No marketplaces: "No marketplaces yet" / "An admin connects a GitHub repository with skills in the configuration."
- Bundles empty: "No bundles yet" / "Group skills into a bundle, then give the bundle to an agent." / New bundle.
- File fails to load, usage empty, read-only: keep the behavior, use the common texts.

### Usage tables

On skill and bundle pages the usage tables scroll 305 to 371 px sideways at 375 px and cut names to 26 px; the bundle's also at 768 px. Below 1100 px use `RecordList` rows: name first, then at most three figures. Add stories: catalog loading, skill and bundle not found and load error, file loading, skill usage in its states.
