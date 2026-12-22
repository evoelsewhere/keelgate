# Design

## Decisions

### The existing middleware, on every public chain

`mw.AuthMiddlewareWithRevocation` exists and is used by triggers, events and skills. The public chains of these controllers change to it:

- agents: the public chain of `Controller`, `ConnectionCatalogController`, `IntegrationController`
- model gateway: `Controller`, `CatalogController`
- tool gateway: `MCPController`, `CatalogController`
- policy service: the chain of `api.Controller`, and `authChain` of `policygw.Controller`

They get the list of revoked tokens as a constructor argument, as the first three services do. A constructor MUST NOT accept a missing list silently. Use the way of `skills/handlers.go`.

`POST /policy/check` and `/policy/query` verify the token of the caller by themselves. Read them, and check the list there too when a person's token can arrive.

Routes under `/internal/`, the runtime routes, the declared-resource routes and the CONNECT listener keep `AuthMiddleware`. Their callers are platform components and containers, whose tokens are never put on the list.

### A failed lookup lets the request pass

This is the decision of the existing middleware: Redis being away must not stop sign-in for the platform. It does not change.

### Open streams need no change

The run stream, the run list stream and the event stream already ask `mw.RevokedSince` and close.

### A guard against the next one

An architecture test, or a lint rule if that is simpler, lists the places that may use the plain `AuthMiddleware`. A new public controller that uses it fails the check with a message that names the other function.

### Rejected

- Checking the list inside `token.Verifier`. The verifier has no storage, and components without Redis use it.
- Making the bundle poll faster. It would not cover a person's token, which has no grant of its own.
