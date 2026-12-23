## Why

People see these pages before they trust the product: sign-in, tenant choice, and the consent page that lets a coding tool act as them. Seen on 2026-12-22:

- **The consent page does not fit a phone.** At 375 px it is cut on both sides and scrolls 49 px sideways (`pages-mcp-consent--several-tenants`). Its card has a dark border that no other page has.
- The consent page says "as you" and lists scopes, but the decision, what the tool will be able to do, stands between a URL, a blue box with three sentences and "OAuth 2.1 PKCE". Tools the person cannot grant are listed in near-invisible grey.
- Sign-in uses a blue gradient background, which `DESIGN.md` does not allow, and half of its card holds only a slogan.
- "Switch failed" says "Your access may have changed" and offers "Continue" without saying where it leads.
- The sign-in error is a grey box with a red dot, above the field, that looks like a note.

It touches "Who is this agent?": consent is where a person delegates to a tool. What is granted does not change.

## What Changes

- One layout for all pages: the logo, one card of 400 px (480 px for consent), plain background.
- Consent reads top to bottom: who asks, as whom, what it can do, what it cannot, decide.
- Errors say what happened and what to do next.

## Capabilities

### New Capabilities

- `sign-in`: the sign-in, tenant choice, failure and consent pages.

### Modified Capabilities

None.

## Impact

- Code: `frontend/src/app/(auth)/**`, `frontend/src/app/auth/**` views. No change to redirects, cookies, state checks or scopes.

## Out of scope

- The identity provider's own pages.
