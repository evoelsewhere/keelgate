## Decisions

```
<- Runs            |                       (oo)
[New run]          |        What should we work on next, Sam?
Your runs          |  +----------------------------------------------+
(o) Move the ...   |  | Describe the task                            |
                   |  |                                              |
                   |  | (oo) Coder v        Enter to send        [^] |
                   |  +----------------------------------------------+
                   |  Picks up tickets and opens pull requests.
                   |  Acts for you, with your access.  About Coder
```

- Composer width 40rem, unchanged animation. The two lines under it are 13 px muted, left aligned with the field, and reserve their height so that a change of agent does not move the composer.
- How it acts: autonomous "Acts as itself, with its own access."; delegated "Acts for you, with your access."
- "Enter to send" shows from `md` with a fine pointer, and only while there is text.
- Cannot start this agent: field disabled, placeholder "You cannot start Coder", line below: "Ask an admin for access, or choose another agent."
- Phone: composer at the lower third, so that the keyboard does not cover it; two description lines at most.
- History pane: "Your runs"; titles on two lines at most; empty text "Runs you start appear here."
- No agents: `EmptyState` bare, icon bot, "No agents to start yet" with the texts of the spec.
- The way out uses the back arrow and "Runs".
- Agent picker: each row shows mark, name, one line of description; the search field shows from 8 agents.

### Loading

The heading, the composer frame and the pane show at once; the agent name in the composer is a skeleton and the field is usable while the lists load. Send waits for the agent. The heading appears without the name when the session is late, and does not play twice. Stories: loading, agents did not load, history did not load. In the picker, descriptions wrap to two lines at 375 px.
