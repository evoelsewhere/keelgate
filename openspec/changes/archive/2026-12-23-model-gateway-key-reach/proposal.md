## Why

Since 2026-12-23 an API key works on every service of Keelgate, within its permissions (`personal-tokens-everywhere`). The API keys page still describes the time before that:

- It says "Keys let tools and scripts call the gateway as you."
- Its figures "Requests" and "Last used" come from the model gateway (`token_id`, `COUNT(*)`, `MAX(created_at)` over its requests). A key that only lists agents shows 0 requests and "Never", so a person who tidies up revokes a key that is in use.

It touches "What can it access?": the page says how far a key reaches. Creating, limiting and revoking work as before.

## What Changes

- The page says that a key uses Keelgate as its owner, with the permissions it was given.
- The figures are named for what they count: "Model calls" and "Last model call".

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `model-gateway-keys`: what the key list says about use.

## Impact

- Code: `model-gateway/keys`. No API change.

## Out of scope

- The last use of a key on any service. No service but the model gateway records it.
