# Tasks

Run Go commands from `backend/` with `GOMAXPROCS=4`.

- [x] 1.1 Send the position at the start of both event streams, with a test of the drop before the first event. Verify that it fails today
- [x] 1.2 Report it through the client, and keep it in the run feed with the flag. Verify the test of the feed, also with position 0
- [x] 1.3 Send the tenant's position on the run list stream, with a test for a tenant with and without earlier events
- [x] 1.4 Check that the portal's readers and the proxies pass a message without data on, or ignore it. Change nothing in the UI team's files
- [x] 1.5 Correct the two ADRs and the architecture page
- [x] 1.6 vet, `GOOS=linux golangci-lint run --allow-parallel-runners` for the touched packages, and their tests pass
