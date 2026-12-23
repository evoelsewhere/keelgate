# Proven fix trial: one-page plan

**Status:** Agreed on 2026-12-23
**Date:** 2026-12-23
**Agreed with:** Khuonghung, whose agents this changes.

## Why

An agent saying "done" is not proof. On pull request 9 the reviewer agent answered "pass" while four automatic checks on the same version were failing. This trial tests one idea: **a fix counts only when a machine has seen the problem before the fix and seen it gone after.**

It does not test whether people need the factory. Only real reported problems can show that.

## What we learned from Khuonghung's work (issue 8, pull request 9)

**Keep**

- The issue was clear: the problem, who it affects, checkable criteria and what is out of scope.
- The reviewer proved its findings by running tests, often on both versions. It found four faults, one of them caused by an earlier fix.
- The Implementer answered each finding with cause, fix and evidence.
- Work starts only when a person tags the bot.

**Change**

| What happened | Change |
|---|---|
| Five commands (`implement`, `approve`...) before work started, because the agent that answered could not write code | One command, `fix`. The first reply says what will happen, or what is missing |
| The reviewer passed a version with failing checks | The reviewer starts only when all checks are green |
| Most of the tests written as proof were thrown away | The proving test is always part of the fix |
| Agents could not run the full checks: their sandbox has 1 GB of memory | GitHub's machines run them and decide |
| Every reply says its "pstack" skills are not installed | Install them, or remove them from the instructions |

## Approaches considered

| | Approach | For | Against |
|---|---|---|---|
| A | The agent runs `evo-proof` itself | Quickest | The agent can edit the rules it is judged by, and has too little memory |
| **B** | **GitHub runs `evo-proof` on every fix, using rules from `main` (proposed)** | The agent cannot change the verdict by editing its own branch; small to build | Needs a little work in `evo-proof` first |
| C | Build proof into `keelgate` with its own page | Best to look at | Large, and unproven. Reconsider after the trial |

## How a fix works

1. **Report.** A person opens an issue and comments `@keelgate-bot fix`.
2. **Reproduce.** The agent writes a test that shows the problem. If it cannot, it says so and stops.
3. **Fix.** The smallest change it can make, under 300 lines, with a fix record.
4. **Prove.** GitHub runs the test on the old and new versions with `evo-proof`, then all the usual checks.
5. **Review.** The reviewer agent starts only if step 4 is green.
6. **Decide.** A person reads the fix record, then merges or sends it back.

It stops and tags a person after 2 failed attempts or at the spending limit.

**Fix record:** `docs/fixes/<issue>.md`, five short answers: the problem, the evidence, the cause, the fix, and the risk with how to undo it. These records become the knowledge base. Agents search them before starting. A mistake that happens twice must become an automatic check, which is already `evo-proof`'s rule.

**Rules the agent cannot bend**

- The rules file is read from `main`, never from the agent's branch.
- The agent names a test. It does not supply the command that runs it.
- The check runs with read-only access and no secrets, because it runs the agent's code.
- Changing an existing test is allowed but flagged for the person, since some fixes need it.
- "Could not run" never counts as a pass.

## What evo-proof needs first

Tried on 2026-12-23, on a laptop, against the agents' real fix `fcb56e3`:

| Test | Result |
|---|---|
| The real fix, with its test | Accepted: fails before, passes after. Took 34 seconds |
| A test unrelated to the fix | Rejected, correctly |
| **A worthless test that does not even compile on the old code** | **Accepted, wrongly** |
| **Size limit of 5 files, on a branch with 59 changed files** | **Accepted, wrongly:** it counts only uncommitted changes |

So, before the trial (1 and 2 are fixed in evo-proof#1, and 3 is done):

1. "Fails before" must mean the named test ran and failed, not that the code failed to build.
2. The size limit must compare the whole branch with its starting point.
3. `evo-proof` is private and its Actions sharing is off, so `keelgate` cannot use it. The owner turns on sharing inside the organization.
4. Pin one exact version, so the judge does not change during the trial.

People make these changes, not the agents: agents should not edit their own judge.

## The three problems

1. **Pull request 9 fails its checks.** `e2e/skills-fixtures.ts` lacks the required `source` value. Proof: the type check fails before and passes after. The fix goes to that pull request's branch, not to `main`.
2. **A test that proves too little.** `TestWatchTenantRegistry_BurstCoalesced` never counts reloads. There is no broken behaviour to show, so the proof is different: break the feature on purpose, and the improved test must fail. The automatic check does not cover this kind, so the reviewer proves it and a person confirms.
3. **One chosen with Khuonghung**, preferably something a person actually ran into.

We also submit one fake fix on purpose. The check must reject it.

## Success, cost and stopping

- Every accepted fix has a machine-made before and after result, and a complete record.
- No "pass" from the reviewer while a check is failing.
- The fake fix is rejected.
- Each decision takes a person under 10 minutes.
- Spending: at most $3 a problem and $10 in total. For comparison, the Implementer and Reviewer had used about $12 in total when last checked.

If a fix still needs a person to redo the checking, stop and rethink before adding anything.

## Not in this trial

Automatic alerts, fixing without being asked, merging or deploying by agents, new console pages, and new features built from specs.

## Order of work

1. Khuonghung reads and agrees this plan.
2. Make the `evo-proof` changes above.
3. Add the GitHub check, the rules file and the fix record template. Test it with the fake fix.
4. Update the agents' instructions and the `fix` command.
5. Run the three problems, then decide: continue, change or stop.

If it continues, making this a permanent part of `keelgate` needs a PRD and an ADR, as the project requires.
