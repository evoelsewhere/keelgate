## Why

An environment decides which image an agent's sandbox runs, how large it is and what it can reach. Seen in `pages-environments--*` on 2026-12-22:

- The list cuts every size ("4 CPU 8Gi memory ...") and every description at 1280 px, while a third of the width is empty.
- "8 hosts" does not say which. An environment that can reach any host ("*") looks like one that reaches a single one.
- "Image runs as uid 0, want..." is a cut warning inside the image cell.
- The wizard's image table does not fit at 375 px: the description runs over the address and the last column is cut.
- The create wizard asks for a starting point and shows the image table, name and description in one step called "Start".
- "Effective access" is a card in a card with an outlined list in it.

It touches "How does it connect?" and "What can it access?": reachable hosts are named in the list. Rules do not change.

## What Changes

- The list shows what can be reached first, says "Any host" when that is so, and gives size its full text.
- Image warnings show in words on their own line.
- Images in the wizard are option rows, not a table.
- The access step shows one summary sentence and the host list without nested cards.

## Capabilities

### New Capabilities

- `environments`: the environment list and its create and edit steps.

### Modified Capabilities

None.

## Impact

- Code: `environments/_components/**`. No API change.

## Out of scope

- Which hosts and connections are allowed.
