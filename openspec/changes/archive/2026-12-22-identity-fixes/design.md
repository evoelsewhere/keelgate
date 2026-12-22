# Design

## Decisions

### Close first, then record

Revoking a token takes these steps: block the token's ID, revoke and block its delegations, delete its grant, mark the row. Any failure ends the attempt with an error, and the row still allows a new attempt. Each step can be repeated: a missing grant counts as deleted.

Marking first and repairing later was considered. It needs a worker and a list of open work for something a person can simply repeat.

The steps run on a detached context with their own timeout, so a client that leaves does not stop them.

A repeated attempt must also block delegations that the first attempt revoked and did not block. So the repository returns every delegation of the token that was revoked within the lifetime of a delegation token.

### A scope edit may leave a token with less, never with more

The edit deletes the grant it read, creates the new one, and stores it. The store locks the row and returns the grant that the row held. If that is another one, a second edit ran in between, and that grant is deleted as well.

When a step after the delete fails, the token has no scopes until the edit is repeated. Creating the new grant first was considered. It leaves too much access when the delete fails.

### Retry discovery in the background

The ADR describes a new attempt on the next sign-in request. A background attempt every 15 seconds while a tenant is off keeps requests free of discovery and recovers without a visitor. The ADR gets this amendment.

A tenant whose issuer did not change keeps its loaded provider. A tenant whose issuer changed must not keep the old one.

### Leave out names with a comma

Roles travel as one comma-separated text in tokens, sessions and policy. Changing that format touches every reader. No role with a comma can be created or matched today, so nothing that works is lost.
