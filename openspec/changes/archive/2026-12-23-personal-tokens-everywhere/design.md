# Design

## The prefix

`token.Verifier.Verify` removes one leading `keelgate_` before it verifies. Every service but identity verifies through it, and so do the policy routes that take a token in the body. Identity verifies with its own key and does the same in `parseToken`.

A service that passes the caller's token on, such as the tool gateway to the keelgate MCP server, can pass it unchanged, since the next service removes the prefix as well.

The separate step of the model gateway is removed. The alternative, that step in the chain of every service, has to be remembered for each new service and does not cover tokens in a body.

## Identity

The routes without a required scope keep `rejectPATMiddleware`. The directory routes lose it: `GET /users`, `/users/{id}`, `/users/names`, `/integrations/{integration}/members` and `/integration-link-counts`.

A person reads their own profile without a scope. A personal access token does not: its owner's email is not in the token, so it needs `identity:users:read` there too. Names stay open to every principal of the tenant.

## Risk

A leaked token already reached the other services without its prefix, so this gives it no new access there. A run of a delegated agent that a token starts acts with the access of the person, not of the token. That is Decision 3 of the delegated agent ADR and stays as it is.
