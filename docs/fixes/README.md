# Proven fixes

Each file here records one fixed problem: what went wrong, why, and the test that proves it is gone. Search these records before you start on a new problem.

A mistake that happens twice needs an automatic check, not a second record.

## Prove a fix

1. Write a test that shows the problem, and see it fail.
2. Make the smallest fix that makes the test pass.
3. Add `docs/fixes/<issue number>.md` from the template below.
4. Open a pull request titled `fix: ...`.

The **Proven fix** check then runs your test on the old code, where it must fail, and on the new code, where it must pass. A fix by an agent must have a record. For a person it is optional.

## Template

```markdown
# <What went wrong, in one line>

Proof: go backend/internal/skills/service_test.go TestTheProblem

## Problem

What happened, and who noticed it.

## Evidence

What the test printed before the fix.

## Cause

Why it happened.

## Fix

What changed.

## Risk

What could break, and how to undo it.
```

The `Proof:` line takes one of two forms:

- `Proof: go <test file> <test name>` for a Go test. Keep any new helper in the same file.
- `Proof: typecheck <file>` for a TypeScript error in `frontend/`.

## What the check refuses

- A test that passes on the old code, or that fails there for another reason, such as a build error.
- A test that could not run. That never counts as a pass.
- A change of more than 300 lines or 10 files.
- A record with a missing answer.

It warns when an existing test file loses lines. A person then checks that no test was weakened.

A pass means that the test failed before and passes now. It does not mean that the test is honest or the fix is right, so a person still reads both.
