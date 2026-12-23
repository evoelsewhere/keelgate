## Context

The architecture is in the [ADR](../../../../docs/adr/2026-12-23-catalogs-skills-and-plugins.md). This file is about the screens. They follow `portal-page-patterns`.

## Decisions

### Names and addresses

`/catalogs` has the tabs Skills, Plugins, Bundles and Sources. A skill, a plugin, a bundle and a source have pages below it. Everything under `/skills` redirects. The Model Gateway page is "Model catalog".

### A file browser for skills and plugins

One component shows the folder tree beside the selected file, in a skill, a plugin and a preview. On a phone, the tree is a list and a file opens over it with a way back. The selected file is in the address, so it can be shared. Markdown is drawn, with a switch to its source. Code has line numbers and colors from the achromatic palette. Images are drawn on a neutral ground. A binary or very large file says what it is and how large.

### A skill

Tabs: Files (first, with `SKILL.md` open), Overview facts beside it, Usage. The side column names what the frontmatter sets, the references with a mark on a broken one, the bundles and the plugin it belongs to.

### A plugin

The header has name, version, author, source and "Add to bundle". The first block answers "What does an agent get?" as a table: one row for each kind of part, one column for each harness, with a reason under a "no". Programs come next, in a section of their own that says that nothing runs until it is accepted: the exact command, the file it runs, and the switch with the person and date. Then the other parts, then files.

### States

- A plugin imported before this release: "Only its skills are here. Update or import it again to get its other parts."
- Someone without `skills:write` sees who accepted a program, and no switch.
- A program whose plugin changed: "Changed since it was accepted. It does not run until someone accepts it again."

### Colors

Status is a small dot with words, never a colored fill. A program that waits uses the amber dot.
