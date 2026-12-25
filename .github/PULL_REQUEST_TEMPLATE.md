<!-- The Evidence check reads this description: https://github.com/evoelsewhere/keelgate/blob/main/CONTRIBUTING.md#evidence
Remove a section that does not apply: a small fix needs only what and why, how it was tested and the checklist, which is required.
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

## Checklist

<!--
Required: the Evidence check fails while an item is open. Tick it when the answer is yes, or leave it open and write why
it does not apply after it, such as "n/a: no SQL here". Not needed for a change of documentation.
CI runs lint, types, unit and integration tests and the migration rules. These are what it cannot see.
-->

**Who may do what**

- [ ] **Access**: rights are checked before the action, and nobody and no agent gets more than the person it acts for.
- [ ] **Tenant**: every query, cache key and lookup takes the organization from the verified token.
- [ ] **Secrets**: no credential reaches an agent, a log, an event or an error text.

**When things go wrong**

- [ ] **Outage**: when a service it calls is down, it says so. It does not show "none", allow, or delete.
- [ ] **Restart**: a stop between any two steps loses nothing, does nothing twice and leaves nothing behind.
- [ ] **Races**: two people, two workers or a double click at once end in one right result.
- [ ] **Limits**: every body, file, number and list from outside has an upper bound.

**Data and rollout**

- [ ] **Truth**: what the screen or the API says is what is stored, after a save and after a failure.
- [ ] **Old data**: rows, settings and clients from before this change still work.
- [ ] **Rollout**: services that still run the old version work with a new schema, and a revert is enough to undo this.

**Proof**

- [ ] **Test**: a test fails without this change. With SQL, `make test-postgres` passes too: CI does not run it.
- [ ] **Interface**: a changed page has a story, and works with the keyboard and on a phone.
- [ ] **Docs**: the documentation says what is true now, and every commit is signed off (`git commit -s`).
