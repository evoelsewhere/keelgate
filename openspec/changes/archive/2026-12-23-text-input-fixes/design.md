# Design

## Decisions

### Remove the character, once, where JSON is read

`DecodeJSON` reads the body, removes each `\u0000` escape and decodes the rest. Every handler of the control plane uses it, the callbacks of the session-manager included, so one place covers all. It works on the bytes, because some requests keep a part as raw JSON. A backslash that is itself escaped, as in `\\u0000`, is not an escape and stays. An error of the body's size limit must still answer 413.

Refusing the request with 400 was rejected. A run event cannot be sent again in another form, and a person who pastes such text cannot see what is wrong with it. `integrations.ResolvePath` removes the character for the same reason.

Cleaning in each repository was rejected, because there are too many writes to cover.

The same function, `StorableJSON`, replaces what else Postgres refuses with U+FFFD: half a surrogate pair, which a tool that cuts its output inside an emoji sends, and bytes that are not UTF-8. A valid pair stays.

`DecodeBody` stays as it is. The model gateway reads prompts with it and passes them on.

### Refuse it in a URL

A new middleware answers 400 when the decoded path or a decoded query value holds a NUL or is not valid UTF-8. It is in the chain of identity, keelgate-agents, triggers, events, the policy service, the skills service and the inference gateway. It is not in the gateways that pass a URL on.
