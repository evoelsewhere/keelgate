## Context

Follows `portal-page-patterns`.

## Decisions

- One column, max 60rem. Header: initials mark, name; facts: Email, User id (copy), Tenant.
- Linked accounts: "Link your accounts so that agents know a comment or message is from you." Rows: mark, system and workspace, state ("Linked as dev-operator", "Matched by email as ...", "Not linked"), action outline: Link, Unlink as ghost.
- Permissions: table Resource, Can, From ("Role platform-admin", "Direct grant"). Search from 12 rows on. A grant's id is a tooltip.
- API keys: name, status words of `model-gateway-keys`, expiry; header link "Manage API keys".
- Sections are cards with a 16 px heading, not three tables with different columns widths.
- Phone: action under the state, full width.
- Unavailable parts: one line in the section with Try again.
- No integrations: the section is absent.

At 375 px "Link Slack account" is off the screen and the scope chips are cut. Rows replace the tables below 1100 px. Add stories: loading, long names.

### A token that could not be revoked

Revoking a token or changing its scopes can answer 503. Keep the row and what the person chose, and say what is true in the dialog. After a revoke: "The token was not revoked and still works. Try again." After a scope change: "The scopes were not saved. The token may have no scopes until you try again."
