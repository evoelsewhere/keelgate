## 1. Reclaim

- [x] 1.1 List finished trigger runs and the memory each sandbox holds, with a Postgres test
- [x] 1.2 End the longest idle ones when idle agents are not enough
- [x] 1.3 Refuse a message to a run that ended as it arrived

## 2. Wait

- [x] 2.1 Keep a run that waits for host memory queued
- [x] 2.2 Keep asking for a sandbox within its budget; refuse at once what never fits

## 3. Checks

- [x] 3.1 Two triggers in a row on budgets of 5 and 6 GiB, on a full install
- [x] 3.2 ADR amendment and guides
