<!--
One change for each pull request, with a title like `fix(console): say why a draft did not load`.
Delete a section that does not apply. A small fix needs only the first two and the checklist.
This page is public: no names, server addresses or credentials. Report a vulnerability as SECURITY.md says, not here.
-->

## What and why

<!-- What went wrong or was missing, and for whom. Then what changes for them. -->

Closes #

## For the reviewer

<!-- Where to start reading, a choice you made and what you turned down, and what you are not sure of. -->

## How it was tested

<!-- What you ran and what it printed. For a bug: the test that fails without the fix. -->

- **Tests:**
- **By hand:** <!-- the steps, and what you saw -->
- **Not tried:** <!-- such as a running install, a phone, another harness -->

## On screen

<!-- When something on a page changes. Light or dark, whichever shows it. Use example data. -->

| | Before | After |
| --- | --- | --- |
| 1280 pixels | | |
| 375 pixels | | |

## What it could break

<!-- Answer in a few words. "No" is an answer. -->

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

CI runs lint, types, unit and integration tests, and the migration rules. These are the ones it cannot see:

- [ ] A test fails without this change, or "How it was tested" says why there is none.
- [ ] SQL changed: `make test-postgres` passes.
- [ ] A page changed: it has a story, and works with the keyboard.
- [ ] The documentation says what is true now.
- [ ] Every commit is signed off (`git commit -s`), as [CONTRIBUTING.md](https://github.com/evoelsewhere/keelgate/blob/main/CONTRIBUTING.md#developer-certificate-of-origin) asks.
