## Why

An admin opens Policy to answer: who can do what, why was something refused, and is the policy live. Seen in `pages-policy-*` on 2026-12-22:

- The Overview spends its first screen on four rings that show counts by type ("Grants 9"), a coverage bar and a definition of a bundle. Whether the policy is live is a badge at the top right.
- The page that answers the main question, Evaluate, is the last item, and has two tools on one page with three sentences of explanation in a box.
- Roles and Grants open as cards with chips for every scope. Nine grants fill two screens; comparing two of them is not possible. Each page has a permanent explanation box.
- Grants name their principals in three ways: slug, email, or "trigger:5c0e9a14-7b3d-...".
- Dialog labels are in capitals.
- Routes and Vocabulary fit their purpose and need only the common patterns.

It touches "What can it access?". Rules, checks and permissions do not change.

## What Changes

- Overview answers "Is the policy live?" first, then offers a check, then shows the recent changes. The rings go; their counts become one strip whose figures open the pages.
- Evaluate leads with the question "Can someone do something?" and shows the answer with its reason. The scope lookup follows as "What can someone do?".
- Roles and Grants are tables first; cards stay as the second view for roles.
- Explanations move to "About roles" and the like.

## Capabilities

### New Capabilities

- `policy-pages`: the policy overview, roles, grants, routes, vocabulary and evaluate pages.

### Modified Capabilities

None.

## Impact

- Code: `policy/**`. No API change.

## Out of scope

- The sidebar's items and order.
- Changes to how a decision is made.
