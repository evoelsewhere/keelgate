# Design

## Decisions

### A lock that writers share and a removal holds alone

`vocabulary` gets a method that runs a function in a transaction which holds `pg_advisory_xact_lock_shared` on one key for the vocabulary. `CreateGrant`, `UpsertRole` and the applier of `PolicyRole` do their check and their write inside it. The repositories join the transaction of the context, as elsewhere. `DeleteOrphans` takes `pg_advisory_xact_lock` on the same key as the first statement of its transaction.

Under `READ COMMITTED` each statement sees what was committed before it. A writer that waited for a removal then finds the scope gone and answers as for any unknown scope. A removal that waited for a writer finds the new grant and takes the scope out of it.

The lock comes before every other lock of these transactions, also before the lock per role, so they cannot wait for each other in a circle. Writers do not wait for each other. A removal is short: it calls nothing outside the database.

### Rejected

- Locking the rows of the vocabulary. A removal deletes many rows in no fixed order, and a writer locks several, so two of them could block each other.
- Removing unknown scopes from all grants at each registration. Grants also hold scopes that name data and are not in the vocabulary.
