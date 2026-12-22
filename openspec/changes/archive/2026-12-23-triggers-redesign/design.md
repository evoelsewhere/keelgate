## Context

Follows `portal-page-patterns`. The agent page's Triggers tab renders `TriggerList`, `TriggerDetailModal`, `DeliveryGrid` and the wizard, so check it after each step.

## Decisions

### Layout, from 1100 px

```
Triggers                                                    [New trigger]
What starts work: webhooks, chat commands, schedules and manual runs.
Triggers | Deliveries
Last 24 hours                                               [24h|7d|All]
| Needs attention 3 | Active 11       | Deliveries 63   | Success 93% | Dispatch 840ms |
| failing or paused | across 5 agents | authenticated   | 4 failed    | p95 2.2s       |
[Search triggers....] [All 13|Webhook 4|Chat 2|Schedule 4|Manual 3]          [cols]
Trigger                  Starts on        Agent            State      Last   24h    On
(w) review-opened-prs    pull_request     (o) code-review  . Failing  40m    ||||   (o)
    github-example-org
```

- Strip and period row show on both tabs. "All" shows two figures: Needs attention and Active.
- Needs attention: `onSelect` toggles `attention=1` in the address. It lives with `kind` and `source` in the filter state and resets the page.
- `needsAttention` in `_types/stats.ts` stays the single definition. It covers auto-pause and consecutive failures; add the missing source, with a test.
- Kind labels: All, Webhook, Chat, Schedule, Manual, and Event when the tenant has one. No icons in the control. Below 1100 px it scrolls sideways in a `ScrollRow`; the select goes.
- Columns: Trigger `minmax(0,1.4fr)` min 13rem (name 14/500 sans, source 13 subtle); Starts on 8rem (mono only for event types and cron); Agent 9rem; State 8rem; Last fired 5rem; Activity 6rem; On 4rem. `Badge` around "Starts on" goes.
- State words: "Working", "Failing" (consecutive failures, with the count as tooltip), "Paused after failures", "Source deleted", "Off", "Never fired". Failures that a success followed do not change the state; the Activity cell adds "4 failed" in 12 px subtle under the bars. One state per row, most urgent first. The managed-in-git badge stays after the name.
- Default order: attention first, then name. Sorting by a column replaces it.

### Deliveries

Columns: Status 7rem (Started, Skipped, Failed, Verified, Duplicate, Missed), Trigger `minmax(0,1.2fr)` with source under it, From 9rem, Event 8rem, Result `minmax(0,1fr)` ("Run run_3f61" as a link, "2 runs", or the reason in words, never raw JSON when a reason exists), Time 5rem, Received 5rem at the right. The filters are search, status, sender.
"dispatched" reads "Started" everywhere, because a trigger's own list already says so.

Detail dialog: 40rem wide, title "pull_request from github-example-org", status and reason first, then `FactList`, then the payload with copy.

### Trigger dialog

- Title row: name, kind and source under it, then "On" with the switch at the right next to close. The switch no longer touches the name and does not take focus on open.
- First, when it needs attention: a callout with the reason, the time and an action ("See failed deliveries", or "Turn on").
- Strip: Deliveries, Started, Failed, Waiting now, Last fired. "Consecutive failures" shows only in the callout.
- Facts: Endpoint (mono, copy), Source (link), Agent (mark, name), Capacity ("6 at a time, then wait").
- Deliveries list as on the page, without its own card inside the dialog.
- Manual triggers: "Run now" is the primary action, first section.
- Configuration tab: unchanged structure; the selected rail item uses the neutral selection.

### Phones

Header; tabs, before the figures, so the choice of list stays reachable; period; a strip of two figures. Rows: the name alone on the first line, with the switch at the right (44 px target); state, "starts on" and agent on the second. Search on its own row; filters scroll under it.

First row within 500 px of the page top at 375 px. To reach it, the phone strip shows Needs attention and Success only: the filter counts the triggers, and the Deliveries tab holds the deliveries.

### States

- Empty: "No triggers yet" / "A trigger starts an agent when something happens: a webhook, a chat message or a time." / New trigger.
- Filtered: "No triggers match" / Clear filters.
- Error: "Triggers did not load" / message / Try again.
- Deliveries empty: "No deliveries in the last 24 hours" / "Each webhook, message or scheduled time that reaches a trigger appears here."
- Loading: header, tabs, strip skeleton, eight rows; `loading.tsx` matches.

### Wizard

Step text from the shared `Wizard`. The "Policy-checked" box in the rail becomes one line in the Review step. Option cards keep the radio on the right; the source cards show the integration's icon instead of one repeated symbol. The disabled Continue says why ("Give the trigger a name") beside the button, not in a bar at the top: `Wizard` draws an error `hint` in its footer, left of the buttons, and above them on a phone, tied to the button with `aria-describedby`. A `warning` hint stays above the step.

### Load error

Today a failed load shows the banner, zero figures and "No triggers yet". On an error show the error state only: no strip, no list, no "New trigger" in an empty state. Stories: read-only list, deliveries empty and error.
