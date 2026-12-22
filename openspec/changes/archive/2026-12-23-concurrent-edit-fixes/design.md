# Design

## Decisions

### Compare `updated_at`, then try again

Every edit of a row sets `updated_at`, and the service reads it with the row. Counters and the automatic pause do not set it, so a busy source or a pause causes no conflict. The repository already locks the row before it writes, so it can compare the two there and return `ErrTriggerConflict`, or a new `ErrSourceConflict`, when they differ. The service then starts over: read, check permissions, apply, write. The permission checks run again because they depend on the stored row.

Holding the row lock during the whole edit was rejected. The checks call the agents and the policy service, and a delivery waits for the same lock.

Writing only the fields of the request was rejected. Some rules span fields, such as coalescing with overflow, and two valid edits could end in a row that breaks one.

### Grants

An edit that replaces a routed trigger's grant keeps its own guard and answers 409 at the first conflict, as today. Its new grant is removed then. The comparison of `updated_at` applies to it too.

### Declared resources

`keelgate apply` writes through the same functions. A conflict there is an error of the attempt, and the next pass applies the resource again.
