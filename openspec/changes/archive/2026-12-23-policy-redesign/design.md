## Context

Follows `portal-page-patterns`. Addresses and sidebar items stay.

## Decisions

### Overview

```
Policy  . Live
Who may do what in this tenant.                                [Check access]
| Last built      | Grants 9      | Roles 4          | Scopes 20      | Routes 19  |
| 3m ago          | 3 agents, 6.. | 3 custom         | 1 not used     | 5 services |
+ Recent grants                                                      View all +
| table: principal, type, scopes (first, +n), created                          |
```

- Title "Policy" (the breadcrumb and sidebar say so). Status words: "Live", "Changes not live", "Refusing all requests", "Unknown".
- "Last built" is `last_compiled_at`, the last successful build. Every rebuild writes it again, so it is not the time the policy went live. While a build is failing, changes made after it are not live.
- Not live: callout with that time and what still works. The API gives a state and a time but no reason, so the callout points to the policy service's log.
- Figures of the strip link to their pages; `onSelect` is for filters, so use the hint as the link ("View grants").
- "Check access" is the primary action and opens Evaluate.
- Recent grants: the grants API orders by principal, not by age, so the page reads every grant to find the newest five.
- About policy: the old bundle text in two sentences.
- "1 not used" links to Vocabulary with the unused ones when that filter exists; else plain text.

### Roles

- Table: Role (name; "Reserved", git badge), Scopes ("agents: read, write", first two resources, "+n"), Budget, Used by when the API returns it, Created; menu Edit, Delete. Row opens the role dialog (view for reserved).
- View switch stays, table first. "Create role" primary.
- About roles: "Your identity provider sends role names at sign-in. A role here turns such a name into scopes. People with several roles get the scopes of all."

### Grants

- Table: Principal (name; email or id under it), Type (Agent, Person, API key, Trigger), Scopes, Budget, Created; menu for people's grants, a link "Open agent" and so on for the others.
- Filter: All, People, Agents, API keys, Triggers. "PAT" and "Human" do not appear in the interface.
- Trigger grants: the trigger's name when the page can resolve it, else "Trigger 5c0e9a14" with the full id as tooltip and copy in the dialog.
- "Create grant" primary; its wizard says "Person" for "User".
- About grants: one sentence each for direct access and for grants managed elsewhere.

### Dialogs

`FactList` with sentence-case labels; scopes grouped by resource: "mcp:github  read, write", with a copy control for each full scope and "Copy all".

### Routes and Vocabulary

Common header, toolbar and columns only. Vocabulary: one table with the resource as group rows instead of a card and header per group; "Used in" as text "6 grants, 3 roles"; the format rule moves to About. Routes: method as plain mono text; service, path, scope.

### Evaluate

```
Evaluate (about)
Check what someone may do, with the same rules that are enforced.
+ Can someone do something? ----------------------------------------+
| Who [Person v] [id]  Scope [agents:read v]  With role [v]  [Check] |
| Allowed. The role ml-engineer holds agents:read.                   |
+ What can someone do? ---------------------------------------------+
| [Person v] [dev@...] [Look up]   7 scopes: from roles, from grants |
```

- The check takes a principal and a scope, not a method and a path, and optionally roles. "With role" is offered for a person only: roles apply to people, and another person’s sign-in roles are not known here. API keys cannot be checked.
- The API answers with a code such as `role:ml-engineer` or `deny:no_matching_grant`; the page puts it into words.
- The answer is an `aria-live` region: icon, "Allowed" or "Denied" in 16/500, the reason below.
- Lookup result: a table with Scope and "From" instead of nested boxes.
- Your own session loads as today.

### Phone

Rows: name and type; scopes line; menu. Evaluate stacks its fields.

### States

Empty roles, grants, routes, vocabulary: title, one sentence, action for people who may. Errors: "Grants did not load" and so on.

All policy tables use rows below 1100 px (`useFitsTable`), not from 768 px. Add stories: loading, read-only, delete confirmation.

### A role without a budget

`PUT /policy/roles` without a budget keeps the stored one and returns it. To clear it, `PATCH /policy/roles/{role}/budget` with null. A person without the budget permission sees the budget read-only and can still save the role.
