## Why

A person opens Profile to link their GitHub or Slack account and to see what they may do. Seen in `pages-profile--*` on 2026-12-22:

- "Link Slack account" is a primary button inside a row; with three systems there are three.
- Nothing says why to link an account.
- Permissions name a grant by its id ("grt_7c20e5a4") and list chips without order.
- API keys repeat the API keys page without an action or a link to it.

It touches "Who is this agent?": a linked account is how an event is matched to a person.

## What Changes

- Linked accounts say what linking does; their buttons are outline.
- Permissions list what the person may do by resource, with where it comes from.
- The API keys section shows the keys that are active or about to expire, and links to the API keys page.

## Capabilities

### New Capabilities

- `profile`: the profile page.

### Modified Capabilities

None.

## Impact

- Code: `profile/**`. No API change.

## Out of scope

- Changing a name, email or password, which the identity provider owns.
