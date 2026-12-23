## Decisions

### Shell

- Background `--color-background`, no gradient. Logo component centered above the card, 32 px. Card: surface, hairline, radius 8, padding 24 (20 on phones). Card starts at 18vh, at least 32 px from the top; on phones 24 px from the logo.
- The slogan stays as one line under the logo on the sign-in page only, 14 px muted. The shared shell holds the text; `useBrand()` has no slogan.

### Sign-in

Title "Sign in"; "Enter your work email. Your organisation's sign-in page opens next."; Email; Continue (primary, full width); footer text "Single sign-on" goes, because the sentence above says it. While looking up: button "Looking up your organisation". Field errors under the field with `aria-describedby`; other errors as an error callout above it: "Access was denied by your identity provider. Try again, or ask your admin for access." A visitor who is already signed in is redirected by the server, so there is no screen for it; the unused `AlreadySignedIn` goes. A provider that answers `access_denied` leads to the access text, any other provider error to the general one; the provider's own text is never shown.

### Tenant choice

"Choose a tenant"; rows of 48 px with name and chevron; search from 8 tenants on; while one opens, its row shows a spinner and the others are disabled.

### Switch refused

"You cannot open Example Data" (tenant name when known, else "The tenant did not open") / "Your access to it may have been removed. You are still signed in to Example Platform." only if true in the code. Button: "Back to Example Platform" or "Back to the console".

### Consent, 480 px

```
[client mark]  Claude Code wants to use your tools
               It will act as you on the keelgate server.
As      dev@local...asia
        Example Platform                                  [Switch v]
Can     Agents
          List agents                       agents.list
        1 more tool is not available to you  [Show]
Until   its token expires; it asks again after that
[ Allow access ]   [ Cancel ]
Request details v   (server address, client id, redirect address, OAuth 2.1 with PKCE)
```

- Product and client names come from data; no literal product name.
- Tools: description first when the API has one, else the tool name; scope in Request details. Groups with more than 6 tools fold after 6.
- "It only gets tools you can use yourself. Other servers ask separately." as one 13 px line above the buttons. The blue box goes.
- Redirect address is visible in Request details, and shown outside it when it is not a loopback address, because it says who receives the access. Keep any warning that exists today.
- Buttons: Allow access (primary) and Cancel side by side from 400 px, stacked below with Allow first.
- Long values wrap anywhere; no fixed widths inside the card. Fix the cause of the 49 px overflow, do not hide it.
- The page does not know the lifetime, so it reads "Access lasts" / "Until it expires. Then it asks you again."
- Labels are "Acting as", "Can use" and "Access lasts". Each tool is its name in mono with the first sentence of its description under it, two lines at most: a server words its descriptions freely, but not its tool names.

### Consent code

The 49 px come from `CARD = 472` in `consent-flow.tsx`. Replace the fixed width and the 69 inline styles with Hades components. Stories for every state: deciding, authorising, connected, cancelled, submit error, invalid request, long names, no tools. The login story draws a gradient that the real layout no longer has; remove it from the story. If the real layout has none, that part of the proposal is only the story.

### Identity provider down

A tenant whose identity provider is down answers 503 `oidc_provider_unavailable`: "Your organization's sign-in service is not responding. Try again in a few minutes." An unknown tenant keeps 400 `oidc_not_configured`.
