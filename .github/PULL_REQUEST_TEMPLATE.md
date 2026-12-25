<!-- The Evidence check reads this description: https://github.com/evoelsewhere/keelgate/blob/main/CONTRIBUTING.md#evidence
Remove a section that does not apply: a small fix needs only what and why, how it was tested and the checklist.
This page is public: no names, server addresses or credentials. Report a vulnerability as SECURITY.md says, not here. -->

## What and why

<!-- What was wrong or missing, and what this change does about it. Name the issue with `Closes #`. -->

## For the reviewer

<!-- Where to start reading, a choice you made and what you turned down, and what you are not sure of. -->

## How it was tested

<!--
The command you ran after "$ ", and what it printed. For a fix: the test failing before the change and passing after it.
Not needed for a change of documentation. Also say what you tried by hand, and what you did not try.

```text
$ go test ./internal/agents -run TestStop
ok  	internal/agents	1.204s
```
-->

## Screens

<!-- When the change touches the console: a picture of what changed at each size. Otherwise remove this section. -->

### Mobile (375)

### Tablet (768)

### Laptop (1280)

### Desktop (1920)

## What it could break

<!-- Answer in a few words. "No" is an answer. Remove the rows that a change of this kind cannot touch. -->

| Question | Answer |
| --- | --- |
| Can someone act as another person or agent, or reach another organization? | |
| Can an agent do something before policy was asked, or more than the person it acts for? | |
| Can a credential reach an agent, a log, an event or an error text? | |
| Is there a migration? Do the running services work with the new schema until they restart? | |
| Does an API, an event, a setting or a stored value change? What happens to what is already there? | |
| What happens when a service it calls is down, or restarts half way? | |
| Is a revert enough to undo it? | |

## Checklist

<!-- CI runs lint, types, unit and integration tests and the migration rules. These are the ones it cannot see. -->

- [ ] A test fails without this change, or "How it was tested" says why there is none.
- [ ] SQL changed: `make test-postgres` passes.
- [ ] A page changed: it has a story, and works with the keyboard.
- [ ] Every commit is signed off under the [Developer Certificate of Origin](https://github.com/evoelsewhere/keelgate/blob/main/CONTRIBUTING.md#developer-certificate-of-origin).
- [ ] Documentation reflects the change.
