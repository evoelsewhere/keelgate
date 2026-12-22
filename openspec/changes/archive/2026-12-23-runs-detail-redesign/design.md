## Decisions

### Header, wide

```
[PR #12] +2   fix/distance-units
(oo) Review pull request #12, which makes Distance return metres               [Trace]
     (o) Working   Code Reviewer   started 15:20   1m 51s   $0.04 of $5.00   Plan 3 of 5
--------------- hairline plan progress ---------------
```

- Title `text-xl` 600, two lines at most, full text as tooltip. Mark 40 px.
- State: 14 px, 500, in its tone; the rest 13 px muted with tabular figures. Separation by space (12 px), no dots.
- Actions at the right of the title row: Trace (ghost). Details only when the rail is folded. "New run" is in the end line only, where an ended run leaves off.
- The hairline shows only when there is a plan. An ended run without a plan has no bar.
- Rail: "Spend" keeps calls and tokens and drops the big figure, except when the header is folded.

### Phone

- Row 1: panel button, source chip (one, "+n"), Details as an icon button, "..." at the right. Height 44.
- Row 2: title, `text-lg`, two lines; the mark goes to 28 px in front of the state line.
- Row 3: mark, state, time, spend.
- After 48 px of scroll: rows 1 and 3 stay and the title clamps to one line between them. Height change 160 ms, none with reduced motion.
- Composer: one line high until focused or filled; the "Stop ends its current turn" text becomes the button's label.

### Composer states

| State | Strip above the field | Placeholder |
| --- | --- | --- |
| Working | what it is doing now | Message Code Reviewer. It reads this at its next step. |
| Waiting | "Code Reviewer is waiting for your reply" with the pause icon in the warning tone | Reply to Code Reviewer |
| Starting | Starting the sandbox | Message ... |
| Ended | no composer; the end line with how it ended and New run, without the time, spend and tokens the header and the rail show | |

Autofocus on a waiting run only from `md` and only when the person may reply.

### Times

`formatSpan`: under 48 h as now; from 48 h "3d 4h".

### Sessions pane

Unchanged structure. Titles get two lines instead of a cut after 20 characters. The back link says where it leads.

### States

Loading keeps the header's height. Connection lost: the existing banner. Not found: "Run not found" / "It may have been deleted, or you may not have access." / "All runs".

### Loading and unavailable

- Today the page draws placeholders ("Agent", "Main session 0ms") until the run arrives. Replace them: header skeleton (mark, title line, state line), three thread rows, the pane and rail with skeleton lines. No text that looks like data.
- "Run did not load" with `triangle-alert`, the message, "Try again" and "All runs". A lock only when access is denied.
- Stories: loading, unavailable, reconnecting, starting, failed, viewer who may not write.

### A run whose session has ended

Sending a message to it answers 409 `run_closed`. Keep the text in the composer, say "This run has ended." and offer "New run". The same in Chat.
