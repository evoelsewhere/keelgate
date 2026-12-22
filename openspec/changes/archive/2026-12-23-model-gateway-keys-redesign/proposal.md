## Why

People open API keys to create one, see which are in use and revoke the rest; Logs to find out why a request failed; Setup to connect a tool. Seen on 2026-12-22:

- Each key is a card of about 150 px with three icon buttons without words. Four keys fill the screen, and a key that expires soon looks like any other.
- Logs has ten columns at 1280 px. The id takes 15rem, while model and key are cut to "anthropic/cla..." and "code-r...". Token counts take up to four lines, so rows are 60 to 90 px high.
- "Key status" shows "Active" on nearly every row.
- The request dialog lists 20 values, some in boxes and some not, and puts the error of a failed request below them.
- Setup's "Provision an API key" is opened by a solid blue bar across the page with a small chevron in it. It looks like a broken button.
- Setup does not lead to creating a key, although every step needs one.

It touches "How does it connect?": keys are how tools reach the gateway. Creating, limiting and revoking work as today.

## What Changes

- Keys are a table (rows on a phone) with status in words, including "Expires in 5 days", and named actions in a menu.
- Logs shows time, result, model, key, tokens, latency and cost, one line each. The rest is in the columns menu and the dialog.
- The request dialog leads with the result and the error.
- Setup is three steps: create a key, choose a tool, check the connection by following the link to Logs.

## Capabilities

### New Capabilities

- `model-gateway-keys`: the API keys, Logs and Setup pages.

### Modified Capabilities

None.

## Impact

- Code: `model-gateway/{keys,logs,setup}` and their `_components`. No API change.

## Out of scope

- A connection test sent from the console. It needs an API.
