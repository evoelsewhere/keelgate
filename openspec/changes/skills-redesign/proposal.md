## Why

People browse skills to learn what is available and group them into bundles for agents. Seen in `pages-skills-*` on 2026-12-22:

- Cards are 190 px high in two columns, so six skills fill a screen. Each has a generic file icon, an "External" badge that is the same on all, a share button and "View details", though the whole card could open the skill.
- The filter by marketplace, the count, search and the view switch take two rows and three alignments.
- On a skill, the description is cut after one line in the header, and the source, version and slug follow as grey text without names.
- A skill does not say first which agents get it. That answer needs a bundle's page.
- On a bundle, "Edit" is the primary button beside "Delete" at the same size.

It touches "What can it access?" in that a skill's tools are shown before it is added.

## What Changes

- The catalog is a list by default: name, description, source, bundles. Cards stay as the second view, smaller.
- A skill leads with its full description, "In 2 bundles, used by 4 agents" and the tools it asks for.
- Bundles show their agents by mark and name; Delete moves to the menu.
- Share moves into the skill's page.

## Capabilities

### New Capabilities

- `skills`: the skill catalog, skill, bundle list and bundle pages.

### Modified Capabilities

None.

## Impact

- Code: `skills/**`. No API change. If the number of agents per skill is not in the data the page has, show bundles only.

## Out of scope

- Adding marketplaces, which happens in configuration.
