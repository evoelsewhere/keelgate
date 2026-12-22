## Context

Follows `portal-page-patterns`.

## Decisions

### List, from 1100 px

```
Environments (about)                                     [New environment]
The sandbox an agent runs in: its image, size and what it can reach.
Name                    Can reach                         Image           Size
Code review             api.github.com                    acme-go         4 CPU, 8 GB,     [...]
GitHub and Slack for..  github-evoelsewhere, slack-eng                    20 GB disk
Dev registries          Any host (!)                      keelgate-base   2 CPU, 4 GB, ...
```

- Columns: Name `minmax(0,1.3fr)` (name, one line of description; slug in the menu's "Copy slug" and in the dialog); Can reach `minmax(0,1.5fr)`: hosts first, connections on the second line; Image 10rem with a warning line under it in words ("Runs as root"), full text as tooltip; Size 12rem, wraps to two lines, "GB" for Gi.
- Menu: Edit, Copy slug, Delete. A row click opens Edit (view only without permission).
- Search from 6 environments on. Connector filter stays in the header cell.

### Steps

1 Start: from an image, or copy an environment (two option rows). 2 Sandbox: image and size. 3 Access. 4 Review with name and description first. Keep today's order when the code shares state across steps in a way that makes the move costly; then only rename step 1 to "Image and name".

- Image option row: radio, name 14/500, warning in words, description 13 (two lines at most), address mono 12 on its own line, truncated with a tooltip. Search above, "5 of 120" and Show more below.
- Size: option rows Small, Medium, Large with their numbers, and Custom with three fields.
- Access: field "Add a host" with Add; hosts as rows with a remove button; "Add common package registries" as a text button. Connections as option rows. Summary above both: "Agents can reach 3 hosts and 2 connections."
- Wildcard: warning callout "Any host is allowed. Agents can send data anywhere on the internet."
- Review: facts, then reachable hosts and connections as plain lists.

### Phone

Rows: name; "Can reach"; image and size on one line. Menu at the right.

### States

- Empty: "No environments yet" / "Agents run in the default sandbox until you add one." only if that is true in the code; else drop the sentence.
- Error: "Environments did not load".

Add stories: loading, read-only, managed in git, failed submit, failed delete.
